package node

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/libp2p/go-libp2p/core/event"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/peerstore"
	"github.com/libp2p/go-libp2p/core/protocol"
	ma "github.com/multiformats/go-multiaddr"

	"github.com/marinohq/beluga/beluga-go/internal/chat"
	"github.com/marinohq/beluga/beluga-go/internal/discovery/dht"
	"github.com/marinohq/beluga/beluga-go/internal/discovery/invite"
	"github.com/marinohq/beluga/beluga-go/internal/discovery/lan"
	"github.com/marinohq/beluga/beluga-go/internal/filex"
	"github.com/marinohq/beluga/beluga-go/internal/identity"
	"github.com/marinohq/beluga/beluga-go/internal/keyring"
	"github.com/marinohq/beluga/beluga-go/internal/nearby"
	"github.com/marinohq/beluga/beluga-go/internal/onion"
	"github.com/marinohq/beluga/beluga-go/internal/p2p"
	"github.com/marinohq/beluga/beluga-go/internal/store"
	"github.com/marinohq/beluga/beluga-go/internal/wire"
)

// ErrUser marks failures whose message is safe to show to the user (no keys, secrets or addresses).
var ErrUser = errors.New("node")

// ErrFileGone is an ErrUser: the file of a file item is no longer on disk.
var ErrFileGone = userErr("the file is no longer there")

// ErrNoKeyring is an ErrUser: Protect can't keep a key here.
var ErrNoKeyring = userErr("this computer has no keyring that Beluga can use (it may be locked); set a passphrase instead")

const (
	streamTimeout = 30 * time.Second
	historyLimit  = 1000
	// DefaultAutoAccept is the largest incoming file accepted without asking the user (spec §5.3).
	DefaultAutoAccept = 25 << 20
)

// errUnreachable and errNoAnswer are ErrUsers for a peer that may answer later: contact.add keeps trying (adding.go).
var (
	errUnreachable = userErr("peer unreachable")
	errNoAnswer    = userErr("no answer from peer")
)

func userErr(msg string) error { return fmt.Errorf("%w: %s", ErrUser, msg) }

// Config configures a node.
type Config struct {
	DataDir     string
	Listen      []string
	Downloads   string // default <DataDir>/downloads
	MaxFileSize uint64 // default filex.DefaultMaxSize
	// AutoAccept is the largest incoming file accepted without asking (default 25 MiB). Larger offers wait for
	// AcceptFile, at most filex.AcceptTimeout.
	AutoAccept uint64
	// Passphrase encrypts the identity at rest (file version 2). Never logged.
	Passphrase []byte
	// Protection says where Passphrase came from (node.info). Empty: "passphrase" if there is one, else "none".
	Protection keyring.Source
	// Keyring is where identity.protect keeps a new key (nil: it can't), and KeyringAvailable whether it answered.
	Keyring          keyring.Keyring
	KeyringAvailable bool
	// Lock is the data folder's lock if the caller has it (LockDataDir); nil takes it. The node releases it.
	Lock io.Closer
	// LAN sends blinded beacons that only contacts recognise and refreshes contacts' addresses from theirs
	// (spec §7).
	LAN bool
	// DHT joins Beluga's private DHT, seeded from contacts only, to find contacts whose addresses changed.
	DHT bool
	// PortMap asks the local router to forward a port (UPnP / NAT-PMP).
	PortMap bool
	// RelayService lets this node relay for others: "" (off, default), "contacts" or "any" (ADR 0005).
	RelayService string
	// BehindNAT treats the node as unreachable from the start, so it reserves relay slots with contacts at once.
	BehindNAT bool
	// NoHolePunch turns DCUtR off (testbed: relay-only runs).
	NoHolePunch bool
	// Nearby is the Bluetooth nearby channel (nearby.RFCOMM), or its TCP emulation for tests; nil is off.
	Nearby nearby.Transport
	// NewNearby makes a nearby transport when the user turns nearby mode on at runtime (nearby.set); nil means this
	// node can't (no Bluetooth support on this system).
	NewNearby func() nearby.Transport
	// Tor is the tor program (onion.Locate) for the onion route, the last way contacts reach this node (ADR 0018);
	// "" is none.
	Tor string
	// OnionWhenNeeded runs tor only while an invite is live or nothing else reaches the node (phones: battery).
	// Otherwise it runs all the time.
	OnionWhenNeeded bool
	// addRetry is the first pause between two background tries of a kept invite (addRetryFirst); tests shorten it.
	addRetry time.Duration
	// sweepEvery is the pause between two sweeps of what is kept for a while (sweepEvery); tests shorten it.
	sweepEvery time.Duration
	// saved is called when a received file is at its path and not recorded yet (tests).
	saved func(path string) error
}

// Message is one chat message (stored in the store's message history).
type Message struct{ store.Message }

// Public is the API view of a message (spec/local-api.md).
func (m Message) Public() map[string]any {
	id, _ := identity.NodeIDOf(m.Contact) //nolint:errcheck // keys are validated before messages exist
	out := map[string]any{
		"id": hex.EncodeToString(m.ID), "contact": identity.Short(id), "outgoing": m.Outgoing,
		"text": m.Text, "sent_at_ms": m.SentAtMS, "state": m.State,
	}
	if f := m.File; f != nil {
		file := map[string]any{"name": f.Name, "size": f.Size, "mime": mimeOf(f.Name), "kind": kindOf(f)}
		if f.DurationMS > 0 {
			file["duration_ms"] = f.DurationMS
		}
		if f.Path != "" {
			file["path"] = f.Path
		}
		if f.Transfer != "" {
			file["transfer"] = f.Transfer
		}
		out["file"] = file
	}
	if len(m.ReplyTo) > 0 {
		out["reply_to"] = hex.EncodeToString(m.ReplyTo)
	}
	if m.Sticker != nil {
		out["sticker"] = map[string]any{"pack": m.Sticker.Pack, "index": m.Sticker.Index}
	}
	if m.Edited {
		out["edited"] = true
	}
	if m.Deleted {
		out["deleted"] = true
	}
	reactions := map[string]any{}
	if m.Mine != nil && m.Mine.Emoji != "" {
		reactions["mine"] = m.Mine.Emoji
	}
	if m.Theirs != nil && m.Theirs.Emoji != "" {
		reactions["theirs"] = m.Theirs.Emoji
	}
	if len(reactions) > 0 {
		out["reactions"] = reactions
	}
	if m.Lamport > 0 {
		out["lamport"] = m.Lamport
	}
	return out
}

// Node is a running Beluga peer.
type Node struct {
	onion         *p2p.Onion                // the Tor transport, nil without a tor program
	onionDone     chan struct{}             // closed when runOnion has stopped tor
	onionWake     chan struct{}             // starts a sleeping tor at once (an invite is being made)
	localIPsMoved chan struct{}             // SetLocalIPs got new addresses (the onion watch looks at once)
	onionReady    atomic.Bool               // the onion address is listening: it is in Hints
	tor           atomic.Pointer[onion.Tor] // the running tor, for requests that should go through it (CheckUpdate)
	upd           updateCache
	inviting      atomic.Int32  // invites waiting for the onion address
	addingWake    chan struct{} // runAdding looks at the invites it keeps at once (one was added)
	cfg           Config
	id            *identity.Identity
	host          host.Host
	store         *store.Store
	share         *filex.ShareConfig
	events        broker
	lock          io.Closer // holds the data folder; released by Close

	mu              sync.Mutex
	out             outbox                // guarded by mu (its channel needs no lock)
	incoming        map[string]int        // guarded by mu; open incoming transfers per contact
	incomingTotal   int                   // guarded by mu
	openOffers      map[string]int        // guarded by mu; offers waiting for the user, per contact
	openOffersTotal int                   // guarded by mu
	offers          map[string]chan bool  // guarded by mu; incoming files waiting for the user, by transfer ID
	sendingItems    map[string]bool       // guarded by mu; outgoing file items with a transfer running, by hex ID
	pairSecrets     map[string][]byte     // guarded by mu; per contact (hex public key), for LAN beacons
	relays          relays                // guarded by mu
	toldHints       map[peer.ID]toldHints // guarded by mu; the HINTS last sent per connected contact
	toldProfile     map[peer.ID]uint64    // guarded by mu; the PROFILE version last sent per contact
	addingNow       map[string]bool       // guarded by mu; inviters (public key) a redeem is running for now
	localIPs        []net.IP              // guarded by mu; the device's addresses, from the app (SetLocalIPs)

	protecting sync.Mutex // held during Protect
	protectMu  sync.Mutex
	protection keyring.Source // guarded by protectMu

	nearMu sync.Mutex
	near   nearby.Transport // guarded by nearMu; nil while nearby mode is off

	goodbyes goodbyes

	chatBudgets chatBudgets
	freeSpace   func(dir string) (bytes uint64, known bool) // filex.FreeSpace; tests replace it

	strangers *bucket // contact-protocol streams from non-contacts

	lan *lan.Service // nil unless cfg.LAN
	dht *dht.DHT     // nil unless cfg.DHT

	// life is cancelled by Close; background work (DHT seeding and publishing) runs under it.
	life context.Context
	stop context.CancelFunc
}

// New loads (or creates) the identity and store in cfg.DataDir, starts the libp2p host and
// mounts the protocol handlers.
func New(cfg Config) (n *Node, err error) {
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return nil, fmt.Errorf("node: data dir: %w", err)
	}
	if err := os.Chmod(cfg.DataDir, 0o700); err != nil { //nolint:gosec // a directory needs the x bit; 0700 is owner-only
		return nil, fmt.Errorf("node: data dir: %w", err)
	}
	lock := cfg.Lock
	if lock == nil {
		if lock, err = LockDataDir(cfg.DataDir); err != nil {
			return nil, err
		}
	}
	defer func() {
		if n == nil {
			_ = lock.Close()
		}
	}()
	if cfg.Downloads == "" {
		cfg.Downloads = filepath.Join(cfg.DataDir, "downloads")
	}
	if cfg.MaxFileSize == 0 {
		cfg.MaxFileSize = filex.DefaultMaxSize
	}
	if cfg.AutoAccept == 0 {
		cfg.AutoAccept = DefaultAutoAccept
	}
	if cfg.Protection == "" || len(cfg.Passphrase) == 0 {
		cfg.Protection = keyring.None
		if len(cfg.Passphrase) > 0 {
			cfg.Protection = keyring.FromPassphrase
		}
	}
	id, err := LoadIdentity(cfg.DataDir, cfg.Passphrase)
	if err != nil {
		return nil, err
	}
	key, err := id.StoreKey()
	if err != nil {
		return nil, err
	}
	life, stop := context.WithCancel(context.Background()) //nolint:contextcheck // node lifetime, ended by Close
	st, err := store.Open(life, cfg.DataDir, key)
	if err != nil {
		stop()
		return nil, err
	}
	// A transfer doesn't outlive the node: files still "sending" from the last run wait to be sent again.
	if _, err := st.ResumeSending(life); err != nil {
		_ = st.Close()
		stop()
		return nil, err
	}
	sh, err := filex.LoadShareConfig(cfg.DataDir)
	if err != nil {
		stop()
		_ = st.Close()
		return nil, err
	}
	var onionT *p2p.Onion
	if cfg.Tor != "" {
		onionT = p2p.NewOnion()
	}
	h, err := p2p.NewHost(id, p2p.Config{
		Listen: cfg.Listen, PortMap: cfg.PortMap, RelayService: cfg.RelayService, BehindNAT: cfg.BehindNAT,
		NoHolePunch: cfg.NoHolePunch, Onion: onionT,
		IsContact: func(pid peer.ID) bool { return isContact(st, pid) },
	})
	if err != nil {
		stop()
		_ = st.Close()
		return nil, err
	}
	n = &Node{
		cfg: cfg, lock: lock, id: id, protection: cfg.Protection, host: h, store: st, share: sh, out: newOutbox(),
		incoming: map[string]int{}, openOffers: map[string]int{}, freeSpace: filex.FreeSpace, offers: map[string]chan bool{}, sendingItems: map[string]bool{}, pairSecrets: map[string][]byte{}, toldHints: map[peer.ID]toldHints{}, toldProfile: map[peer.ID]uint64{}, addingWake: make(chan struct{}, 1), addingNow: map[string]bool{}, strangers: newBucket(strangerPerMinute, strangerBurst),
		relays: relays{held: map[peer.ID]reservation{}, retryAt: map[peer.ID]time.Time{}},
	}
	n.chatBudgets.set(chatBurst, chatRate)
	h.Network().Notify(&presence{n: n, last: map[peer.ID]bool{}})
	h.SetStreamHandler(p2p.ProtoContact, n.guard(n.serveContact))
	h.SetStreamHandler(p2p.ProtoChat, n.guard(n.serveChat))
	h.SetStreamHandler(p2p.ProtoChatLog, n.guard(n.serveChat))
	h.SetStreamHandler(p2p.ProtoFilex, n.guard(n.serveFilex))
	h.SetStreamHandler(p2p.ProtoFilex3, n.guard(n.serveFilex))
	h.SetStreamHandler(p2p.ProtoProfile, n.guard(n.serveProfile))
	n.life, n.stop = life, stop
	// Left-over parts go; those that a resume may finish stay (spec §5.7), and those too old to resume go too.
	sweepParts(cfg.Downloads, filepath.Dir(cfg.Downloads) == filepath.Clean(cfg.DataDir), n.sweepPartials())
	if onionT != nil {
		n.onion, n.onionDone, n.onionWake = onionT, make(chan struct{}), make(chan struct{}, 1)
		n.localIPsMoved = make(chan struct{}, 1)
		go n.runOnion(n.life)
	}
	go n.runRelays(n.life)
	go n.runAdding(n.life)
	go n.runSweep(n.life)
	if sub, err := h.EventBus().Subscribe(new(event.EvtPeerIdentificationCompleted)); err == nil {
		go n.runAddressBook(n.life, sub)
	} else {
		slog.Debug("identify events unavailable", "err", err)
	}
	go n.runOutbox(n.life)
	if err := n.startNearby(); err != nil {
		_ = n.Close()
		return nil, err
	}
	if err := n.startDiscovery(); err != nil {
		_ = n.Close()
		return nil, err
	}
	return n, nil
}

// startDiscovery starts the opt-in LAN and DHT discovery (internal/discovery). Both only ever help reach contacts.
func (n *Node) startDiscovery() error {
	if n.cfg.DHT {
		d, err := dht.New(n.host)
		if err != nil {
			return err
		}
		n.dht = d
		go n.runDHT(n.life)
	}
	if n.cfg.LAN {
		svc, err := lan.Start(lan.Config{
			Port: n.tcpPort(), OwnKeys: n.ownLANKeys, ContactKeys: n.contactLANKeys, Found: n.onBeacon,
		})
		if err != nil {
			return err
		}
		n.lan = svc
	}
	return nil
}

// seedDHT dials the contacts whose stored addresses work, so the DHT starts from them and nobody else.
func (n *Node) seedDHT(parent context.Context) {
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	var ids []peer.ID
	for _, c := range n.store.Contacts() {
		pid, err := p2p.PeerIDFromPub(c.Pub)
		if err != nil {
			continue
		}
		if addrs, err := p2p.AddrsFor(pid, c.Hints); err == nil && len(addrs) > 0 {
			n.host.Peerstore().AddAddrs(pid, addrs, peerstore.PermanentAddrTTL)
			ids = append(ids, pid)
		}
	}
	n.dht.Seed(ctx, n.host, ids)
	slog.Debug("dht seeded from contacts", "contacts", len(ids), "routing_table", n.dht.Size())
}

// lanPeer handles a node heard on the LAN: a contact's addresses are refreshed, anyone else is ignored.
func (n *Node) lanPeer(pi peer.AddrInfo) {
	pub, err := p2p.PubFromPeerID(pi.ID)
	if err != nil || !n.store.IsContact(pub) {
		return
	}
	n.host.Peerstore().AddAddrs(pi.ID, pi.Addrs, lanAddrTTL)
	n.showedUp(pub)
	slog.Debug("contact found on the LAN", "peer", pi.ID.ShortString()) // never the address itself
}

// lanAddrTTL is how long an address heard on the LAN is trusted for dialling.
const lanAddrTTL = 10 * time.Minute

// LoadIdentity reads <dir>/identity.cbor, creating it on first run.
//
// With a passphrase the file is kept encrypted (version 2): a new identity is written encrypted, and an existing
// clear (version 1) file is upgraded in place. Without one, a version 1 file still works but stays in the clear.
func LoadIdentity(dir string, passphrase []byte) (*identity.Identity, error) {
	path := filepath.Join(dir, "identity.cbor")
	data, err := os.ReadFile(path) //nolint:gosec // path is inside the node's own data directory
	if errors.Is(err, os.ErrNotExist) {
		if keyring.HasData(dir) {
			return nil, keyring.ErrIdentityMissing // never a new identity over someone's data
		}
		id, err := identity.Generate()
		if err != nil {
			return nil, err
		}
		if len(passphrase) == 0 {
			slog.Warn("new identity saved without encryption; set BELUGA_PASSPHRASE to encrypt it")
			return id, id.Save(path)
		}
		return id, id.SaveEncrypted(path, passphrase, identity.DefaultKDF)
	}
	if err != nil {
		return nil, fmt.Errorf("identity: load: %w", err)
	}
	id, err := identity.ParseWith(data, passphrase)
	if err != nil {
		return nil, err
	}
	switch v, _ := identity.FileVersionOf(data); {
	case v == identity.FileVersion && len(passphrase) > 0:
		if err := id.SaveEncrypted(path, passphrase, identity.DefaultKDF); err != nil {
			return nil, err
		}
		slog.Info("identity file encrypted at rest (upgraded to version 2)")
	case v == identity.FileVersion:
		slog.Warn("identity file is not encrypted; set BELUGA_PASSPHRASE to encrypt it")
	}
	return id, nil
}

// Close stops discovery and the host.
func (n *Node) Close() error {
	if n.stop != nil {
		n.stop()
	}
	if t := n.nearbyT(); t != nil {
		_ = t.Close()
	}
	if n.lan != nil {
		_ = n.lan.Close()
	}
	if n.dht != nil {
		_ = n.dht.Close()
	}
	if n.onionDone != nil {
		<-n.onionDone // tor stopped (Tor.Stop waits at most 5 s)
	}
	err := errors.Join(n.host.Close(), n.store.Close())
	_ = n.lock.Close() // last: another node may start here now
	return err
}

// Identity returns the node's identity.
func (n *Node) Identity() *identity.Identity { return n.id }

// Store returns the node's store.
func (n *Node) Store() *store.Store { return n.store }

// SetLocalIPs gives the node the device's own IP addresses, for a system where libp2p can't list them (Android 11+
// refuses its netlink calls, so invites would hold only loopback). They go in invites and HINTS, for contacts only,
// like the addresses libp2p finds itself; contacts connected now get the new ones.
func (n *Node) SetLocalIPs(ips []net.IP) {
	ips = slices.Clone(ips[:min(len(ips), p2p.MaxLocalIPs)])
	n.mu.Lock()
	same := slices.EqualFunc(ips, n.localIPs, net.IP.Equal)
	n.localIPs = ips
	n.mu.Unlock()
	if !same {
		n.addrsChanged()
		select {
		case n.localIPsMoved <- struct{}{}:
		default:
		}
	}
}

// Hints are this node's addresses for invites.
func (n *Node) Hints() []string {
	n.mu.Lock()
	local := n.localIPs
	n.mu.Unlock()
	out := p2p.Hints(n.host, wire.MaxHints, wire.MaxHintLen, local...)
	if t := n.nearbyT(); t != nil {
		if h := t.Hint(); h != "" && len(out) < wire.MaxHints {
			out = append(out, h)
		}
	}
	for _, h := range n.relayHints() {
		if len(out) < wire.MaxHints && len(h) <= wire.MaxHintLen && !slices.Contains(out, h) {
			out = append(out, h)
		}
	}
	return out
}

// Info is the node.info result.
func (n *Node) Info() map[string]any {
	nid := n.id.NodeID()
	prof := n.store.Profile()
	return map[string]any{
		"portrait": prof.Portrait, "picture": hex.EncodeToString(prof.Picture),
		"impl": "beluga-go", "node_id": hex.EncodeToString(nid[:]), "short": identity.Short(nid),
		"public_key": hex.EncodeToString(n.id.PublicKey()), "listen": n.Hints(), "name": n.store.ProfileName(),
		"contacts":   len(n.store.Contacts()),
		"links":      n.links(),
		"protection": string(n.Protection()), "keyring_available": n.cfg.KeyringAvailable,
		"backup_made": n.store.Settings().BackupAtMS != 0,
	}
}

// Protection says what encrypts this node's identity and store at rest.
func (n *Node) Protection() keyring.Source {
	n.protectMu.Lock()
	defer n.protectMu.Unlock()
	return n.protection
}

// links reports, per connected contact, whether its connections are direct or relayed (spec/local-api.md). The
// testbed uses it to see whether hole punching replaced a relayed connection.
func (n *Node) links() []map[string]any {
	out := []map[string]any{}
	for _, c := range n.store.Contacts() {
		pid, err := p2p.PeerIDFromPub(c.Pub)
		if err != nil {
			continue
		}
		conns := n.host.Network().ConnsToPeer(pid)
		if len(conns) == 0 {
			continue
		}
		direct, relayed := 0, 0
		for _, conn := range conns {
			if _, err := conn.RemoteMultiaddr().ValueForProtocol(ma.P_CIRCUIT); err == nil {
				relayed++
			} else {
				direct++
			}
		}
		out = append(out, map[string]any{"contact": c.Short(), "direct": direct, "relayed": relayed})
	}
	return out
}

// Subscribe returns an event channel and a cancel function.
func (n *Node) Subscribe() (<-chan Event, func()) { return n.events.subscribe() }

// stream adds a sliding deadline to a libp2p stream (filex.Deadliner, filex.LongWaiter).
type stream interface {
	io.ReadWriteCloser
	ExtendDeadline()
	WaitDeadline(d time.Duration)
	proto() protocol.ID // the protocol the two sides agreed on
}

// p2pStream is a libp2p stream with a sliding deadline.
type p2pStream struct{ network.Stream }

func (s p2pStream) ExtendDeadline()              { _ = s.SetDeadline(time.Now().Add(streamTimeout)) }
func (s p2pStream) proto() protocol.ID           { return s.Protocol() }
func (s p2pStream) WaitDeadline(d time.Duration) { _ = s.SetDeadline(time.Now().Add(d)) }

// open opens a stream to a contact with the first of protos (newest first) that both sides support. Nearby streams
// use the last, oldest one: the profile names one protocol per handshake.
func (n *Node) open(ctx context.Context, pub []byte, hints []string, protos ...protocol.ID) (stream, error) {
	pid, err := p2p.PeerIDFromPub(pub)
	if err != nil {
		return nil, userErr("bad contact key")
	}
	addrs, err := p2p.AddrsFor(pid, hints)
	if err != nil {
		return nil, userErr("contact address is not valid for its key")
	}
	if n.nearbyHint(hints) {
		return n.openRace(ctx, pid, pub, addrs, hints, protos)
	}
	return n.openP2P(ctx, pid, pub, addrs, protos)
}

// openP2P opens a libp2p stream, asking the DHT for a fresh record if the stored addresses fail.
func (n *Node) openP2P(ctx context.Context, pid peer.ID, pub []byte, addrs []ma.Multiaddr, protos []protocol.ID) (stream, error) {
	if len(addrs) == 0 && n.dht == nil {
		return nil, errUnreachable
	}
	n.host.Peerstore().AddAddrs(pid, addrs, peerstore.PermanentAddrTTL)
	p2p.ClearDialBackoff(n.host, pid)
	ctx, cancel := context.WithTimeout(ctx, streamTimeout)
	defer cancel()
	s, err := n.host.NewStream(ctx, pid, protos...)
	if err != nil && n.dht != nil {
		// The stored addresses failed: fetch the contact's blinded record, then try once more.
		if found := n.lookupContact(ctx, pub, pid); len(found) > 0 {
			n.addFound(ctx, pid, found)
			s, err = n.host.NewStream(ctx, pid, protos...)
		}
	}
	if err != nil {
		slog.Debug("open stream failed", "peer", pid.ShortString(), "err", err)
		return nil, errUnreachable
	}
	st := p2pStream{s}
	st.ExtendDeadline()
	return st, nil
}

// nearbyHint reports whether the nearby transport can dial one of the hints.
func (n *Node) nearbyHint(hints []string) bool {
	t := n.nearbyT()
	if t == nil {
		return false
	}
	for _, h := range hints {
		if t.Handles(h) {
			return true
		}
	}
	return false
}

// nearbyHeadStart is how long libp2p gets before the nearby channel joins the race. With Wi-Fi off or on another
// network, libp2p can spend its whole timeout on dead addresses; Bluetooth should not wait for that.
const nearbyHeadStart = time.Second

// openRace runs libp2p and the nearby channel side by side (nearby after a head start, or at once if libp2p has no
// address) and keeps the first stream that opens. A second winner is closed.
func (n *Node) openRace(ctx context.Context, pid peer.ID, pub []byte, addrs []ma.Multiaddr, hints []string, protos []protocol.ID) (stream, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type result struct {
		s   stream
		err error
	}
	results := make(chan result, 2)
	go func() {
		s, err := n.openP2P(ctx, pid, pub, addrs, protos)
		results <- result{s, err}
	}()
	go func() {
		delay := nearbyHeadStart
		if len(addrs) == 0 {
			delay = 0
		}
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			results <- result{nil, ctx.Err()}
			return
		}
		s, err := n.openNearby(ctx, pub, hints, string(protos[len(protos)-1]))
		results <- result{s, err}
	}()
	var last error
	for got := 1; got <= 2; got++ {
		r := <-results
		if r.err == nil {
			if got == 1 { // the other path is still running: close it if it also wins
				go func() {
					if late := <-results; late.err == nil {
						_ = late.s.Close()
					}
				}()
			}
			return r.s, nil
		}
		last = r.err
	}
	slog.Debug("both paths failed", "peer", pid.ShortString(), "err", last)
	return nil, errUnreachable
}

// SetName sets this node's display name, sent to new contacts (spec §5.1). An empty name clears it.
func (n *Node) SetName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if !wire.ValidDisplayName(name) {
		return "", userErr("name: at most 64 bytes, no control or direction characters")
	}
	if err := n.store.SetProfileName(n.life, name); err != nil {
		return "", err
	}
	n.tellProfileAll() // contacts see the new name (spec §5.5)
	return name, nil
}

// CreateInvite records and returns a one-time invite URI.
func (n *Node) CreateInvite(ttl time.Duration) (string, error) {
	return n.CreateInviteN(ttl, 0)
}

// CreateInviteN is CreateInvite with at most maxHints addresses (0 = all, up to the protocol's 16), best first:
// a QR code has to stay small.
func (n *Node) CreateInviteN(ttl time.Duration, maxHints int) (string, error) {
	n.onionForInvite(n.life)
	hints := n.Hints()
	if maxHints > 0 && len(hints) > maxHints {
		hints = hints[:maxHints]
	}
	secret := make([]byte, invite.SecretLen)
	if _, err := rand.Read(secret); err != nil {
		return "", fmt.Errorf("node: invite secret: %w", err)
	}
	inv := &invite.Invite{
		Pub: n.id.PublicKey(), Hints: hints, Secret: secret,
		Exp: uint64(time.Now().Add(ttl).Unix()), //nolint:gosec // future time is positive
	}
	if err := n.store.AddInvite(n.life, inv); err != nil {
		return "", err
	}
	return inv.URI()
}

// AddContact redeems an invite with the inviter (spec/app-protocol.md §5.1). An inviter out of reach is not an
// error that ends it: the node keeps the invite and tries again until it expires, and AddContact returns ErrWaiting
// (adding.go).
func (n *Node) AddContact(ctx context.Context, uri, name string) (store.Contact, error) {
	inv, err := n.checkInvite(uri)
	if err != nil {
		return store.Contact{}, err
	}
	if !n.beginAdding(inv.Pub) { // the node is trying this inviter right now
		return store.Contact{}, n.keepAdding(ctx, uri, name, inv)
	}
	c, err := n.redeem(ctx, inv, name, false)
	n.endAdding(inv.Pub)
	if mayAnswerLater(err) {
		return store.Contact{}, n.keepAdding(ctx, uri, name, inv)
	}
	n.stopAdding(inv.Pub)
	return c, err
}

// checkInvite parses an invite of someone else's that can still be redeemed.
func (n *Node) checkInvite(uri string) (*invite.Invite, error) {
	inv, err := invite.Parse(uri)
	if err != nil {
		return nil, userErr("bad invite")
	}
	if inv.Expired(time.Now()) {
		return nil, userErr("invite expired")
	}
	if string(inv.Pub) == string(n.id.PublicKey()) {
		return nil, userErr("that is your own invite")
	}
	return inv, nil
}

// redeem runs INVITE_REDEEM with the inviter. patient: a background try, which waits for this node's tor and gives
// the inviter's onion service minutes rather than seconds (openInvite).
func (n *Node) redeem(ctx context.Context, inv *invite.Invite, name string, patient bool) (store.Contact, error) {
	s, err := n.openInvite(ctx, inv, patient)
	if err != nil {
		return store.Contact{}, err
	}
	defer func() { _ = s.Close() }()
	env, err := wire.NewEnvelope(&wire.InviteRedeem{Secret: inv.Secret, Hints: n.Hints(), Name: n.store.ProfileName()})
	if err != nil {
		return store.Contact{}, err
	}
	if err := wire.WriteMessage(s, env); err != nil {
		return store.Contact{}, errUnreachable
	}
	reply, err := wire.ReadMessage(s)
	if err != nil {
		return store.Contact{}, errNoAnswer
	}
	res, err := wire.Expect[wire.InviteResult](reply)
	if err != nil {
		return store.Contact{}, userErr("bad answer from peer")
	}
	if !res.OK {
		return store.Contact{}, userErr("invite was rejected (used or expired)")
	}
	// The user's name wins, then the inviter's own suggestion. An existing contact keeps its name unless the user
	// gave one (store.Put); a new contact without any name gets its short ID.
	suggested := false
	if name == "" && !n.store.IsContact(inv.Pub) {
		name, suggested = n.store.UniqueName(res.Name, inv.Pub), true
	}
	c := store.Contact{Pub: inv.Pub, Name: name, Hints: inv.Hints, NameSuggested: suggested}
	if err := n.store.Put(ctx, c); err != nil {
		return store.Contact{}, err
	}
	c, _ = n.store.Get(inv.Pub)
	n.events.emit("contact.added", Event{"contact": n.View(c)})
	return c, nil
}

func (n *Node) find(ref string) (store.Contact, error) {
	c, err := n.store.Find(ref)
	if err != nil {
		if errors.Is(err, store.ErrAmbiguous) {
			return c, userErr(fmt.Sprintf("ambiguous contact %q", ref))
		}
		return c, userErr(fmt.Sprintf("no contact %q", ref))
	}
	return c, nil
}

// SendFile sends one file to a contact. The file becomes an item of the conversation first (state "sending"), so
// the apps show it at once; it ends delivered, or failed when the contact can't be reached or the transfer breaks.
func (n *Node) SendFile(ctx context.Context, ref, path string) (map[string]any, error) {
	return n.SendFileAs(ctx, ref, path, "", 0)
}

// SendFileAs is SendFile with what the file is meant as (spec §5.7: "" for what its name says, or "file", "image",
// "voice", "video") and a voice message's or video's length in milliseconds (0 if none or not known).
func (n *Node) SendFileAs(ctx context.Context, ref, path, kind string, durationMS uint64) (map[string]any, error) {
	if _, ok := kindNumber(kind); !ok && kind != "" {
		return nil, userErr(`kind: expected "file", "image", "voice" or "video"`)
	}
	if durationMS > wire.MaxDurationMS {
		return nil, userErr("duration_ms: at most a day")
	}
	c, err := n.find(ref)
	if err != nil {
		return nil, err
	}
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return nil, userErr("not a regular file")
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return nil, err
	}
	item := store.Message{
		ID: id, Contact: c.Pub, Outgoing: true, SentAtMS: uint64(time.Now().UnixMilli()), State: store.StateSending, //nolint:gosec // wall clock is after 1970
		File: &store.File{
			Name: filepath.Base(path), Size: uint64(fi.Size()), Path: path, Transfer: randHex(8), //nolint:gosec // a regular file's size is not negative
			Kind: kind, DurationMS: durationMS,
		},
	}
	if _, err := n.store.AddContactMessage(ctx, item); err != nil {
		return nil, err
	}
	n.events.emit("chat.sent", Event{"message": Message{item}.Public()})
	return n.sendItem(ctx, c, item)
}

// RetryFile sends a waiting or failed outgoing file item again now, as the same item. The outbox does this by itself
// for waiting items when the contact shows up; this is the user's "try now".
func (n *Node) RetryFile(ctx context.Context, ref, id string) (map[string]any, error) {
	c, err := n.find(ref)
	if err != nil {
		return nil, err
	}
	mid, err := hex.DecodeString(id)
	if err != nil {
		return nil, userErr("no such file")
	}
	m, err := n.store.GetMessage(ctx, c.Pub, mid)
	if err != nil || m.File == nil || !m.Outgoing || m.File.Path == "" {
		return nil, userErr("no such file")
	}
	return n.resend(ctx, c, m)
}

// resend claims a waiting or failed item (one transfer per item at a time), marks it sending and runs it.
func (n *Node) resend(ctx context.Context, c store.Contact, m store.Message) (map[string]any, error) {
	if !n.claimItem(m.ID) {
		return nil, userErr("that file is being sent right now")
	}
	// The caller's copy may be old (a transfer of the same item just ended): only the claimed item's state counts.
	if cur, err := n.store.GetMessage(ctx, c.Pub, m.ID); err != nil || cur.File == nil ||
		(cur.State != store.StateFailed && cur.State != store.StateWaiting) {
		n.releaseItem(m.ID)
		return nil, userErr("only a file that wasn't sent can be sent again")
	}
	if fi, err := os.Stat(m.File.Path); err != nil || !fi.Mode().IsRegular() {
		n.releaseItem(m.ID)
		_ = n.setItemState(c.Pub, m.ID, store.StateFailed)
		return nil, ErrFileGone
	}
	id := m.ID
	m, err := n.store.Update(ctx, c.Pub, id, func(m *store.Message) {
		m.State = store.StateSending
		m.File.Transfer = randHex(8)
	})
	if err != nil {
		n.releaseItem(id)
		return nil, err
	}
	n.events.emit("chat.state", Event{"message": Message{m}.Public()})
	return n.sendClaimed(ctx, c, m)
}

func (n *Node) claimItem(id []byte) bool {
	k := hex.EncodeToString(id)
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.sendingItems[k] {
		return false
	}
	n.sendingItems[k] = true
	return true
}

func (n *Node) releaseItem(id []byte) {
	n.mu.Lock()
	defer n.mu.Unlock()
	delete(n.sendingItems, hex.EncodeToString(id))
}

// maxFileAttempts is how many broken transfers of one item the outbox retries before it gives up (failed).
const maxFileAttempts = 5

// sendItem runs the transfer of a new outgoing file item.
func (n *Node) sendItem(ctx context.Context, c store.Contact, item store.Message) (map[string]any, error) {
	if !n.claimItem(item.ID) {
		return nil, userErr("that file is being sent right now")
	}
	return n.sendClaimed(ctx, c, item)
}

// sendClaimed runs the transfer of a claimed item that is "sending". It ends delivered; waiting when the contact
// can't be reached or the transfer broke (the outbox tries again when the contact shows up); or failed when the
// contact declined or the transfer broke too often.
func (n *Node) sendClaimed(ctx context.Context, c store.Contact, item store.Message) (map[string]any, error) {
	defer n.releaseItem(item.ID)
	tid, id, path := item.File.Transfer, hex.EncodeToString(item.ID), item.File.Path
	who := cmp.Or(c.Name, "your contact")
	fail := func(state, msg string, broke bool) (map[string]any, error) {
		n.events.emit("file.failed", Event{"transfer": tid, "direction": "out", "id": id})
		m, err := n.store.Update(n.life, c.Pub, item.ID, func(m *store.Message) {
			if broke {
				m.File.Attempts++
				if m.File.Attempts >= maxFileAttempts {
					state = store.StateFailed
				}
			}
			m.State = state
		})
		if err == nil {
			n.events.emit("chat.state", Event{"message": Message{m}.Public()})
		}
		if state == store.StateWaiting {
			// Waiting is normal (design rule 4), like a pending message: not an error.
			n.keepWaiting(c.Pub) // a file sent during a cut doesn't push the next retry out either
			slog.Debug("file waits for its contact", "why", msg)
			return map[string]any{
				"transfer": tid, "name": item.File.Name, "size": item.File.Size, "contact": c.Short(), "id": id,
				"state": store.StateWaiting,
			}, nil
		}
		return nil, userErr(msg)
	}
	s, err := n.open(ctx, c.Pub, c.Hints, p2p.ProtoFilex3, p2p.ProtoFilex)
	if err != nil {
		return fail(store.StateWaiting, who+" can't be reached right now; the file goes when they're back", false)
	}
	defer func() { _ = s.Close() }()
	// file.started names the transfer before its progress events, so apps can label them (local-api.md).
	n.events.emit("file.started", Event{
		"transfer": tid, "direction": "out", "contact": c.Short(), "name": item.File.Name,
		"size": int64(item.File.Size), "id": id, //nolint:gosec // a file size fits
	})
	var media *wire.Media
	if s.proto() == p2p.ProtoFilex3 {
		m := mediaOf(item.File)
		media = &m
	}
	offer, err := filex.SendFileWith(s, item.ID, path, media, func(done, total uint64) {
		n.events.emit("file.progress", Event{"transfer": tid, "direction": "out", "done": done, "total": total})
	})
	if err != nil {
		if !errors.Is(err, filex.ErrDeclined) {
			giveUp(s)
		}
		if errors.Is(err, filex.ErrNotAccepted) {
			return fail(store.StateWaiting, who+" can't take it right now; the file goes later", false)
		}
		if errors.Is(err, filex.ErrDeclined) {
			return fail(store.StateFailed, "transfer failed: peer declined the file", false)
		}
		return fail(store.StateWaiting, "transfer failed; it goes again when "+who+" is back", true)
	}
	if err := n.setItemState(c.Pub, item.ID, store.StateDelivered); err != nil && !errors.Is(err, store.ErrNoMessage) {
		giveUp(s) // it isn't recorded, so the file goes again
	}
	out := map[string]any{
		"transfer": tid, "name": offer.Name, "size": offer.Size, "contact": c.Short(), "id": id,
		"state": store.StateDelivered,
	}
	ev := Event{"direction": "out"}
	for k, v := range out {
		ev[k] = v
	}
	n.events.emit("file.done", ev)
	return out, nil
}

// giveUp ends a sender's stream with a reset, if it has one: closing it would look to the receiver as if its FILE_DONE had
// been heard.
func giveUp(s stream) {
	if r, ok := s.(interface{ Reset() error }); ok {
		_ = r.Reset()
	}
}

// setItemState records a file item's new state and tells the apps (chat.state).
func (n *Node) setItemState(pub, id []byte, state string) error {
	m, err := n.store.Update(n.life, pub, id, func(m *store.Message) { m.State = state })
	if err != nil {
		slog.Debug("file item state", "err", err)
		return err
	}
	n.events.emit("chat.state", Event{"message": Message{m}.Public()})
	return nil
}

// History returns the last historyLimit messages with a contact, oldest first.
func (n *Node) History(ref string) ([]Message, error) {
	ms, _, err := n.HistoryPage(ref, nil, historyLimit, nil)
	return ms, err
}

// HistoryPage returns one page of a conversation (store.HistoryPage).
func (n *Node) HistoryPage(ref string, before []byte, limit int, fits func(Message) bool) ([]Message, bool, error) {
	c, err := n.find(ref)
	if err != nil {
		return nil, false, err
	}
	var f func(store.Message) bool
	if fits != nil {
		f = func(m store.Message) bool { return fits(Message{m}) }
	}
	ms, more, err := n.store.HistoryPage(n.life, c.Pub, before, limit, f)
	if errors.Is(err, store.ErrNoMessage) {
		return nil, false, userErr("no such message")
	}
	if err != nil {
		return nil, false, err
	}
	readL := uint64(0)
	if n.Receipts() {
		readL = c.ReadL
	}
	out := make([]Message, len(ms))
	for i, m := range ms {
		if m.Outgoing && m.State == store.StateDelivered && m.Lamport > 0 && m.Lamport <= readL {
			m.State = stateRead
		}
		out[i] = Message{m}
	}
	return out, more, nil
}

func randHex(nb int) string {
	b := make([]byte, nb)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// guard authenticates the peer and enforces contact-only access for chat and filex
// (spec/app-protocol.md §5.1). The stream is closed when the handler returns.
func (n *Node) guard(serve func(s stream, pub []byte) error) network.StreamHandler {
	return func(raw network.Stream) {
		s := p2pStream{raw}
		pid := raw.Conn().RemotePeer()
		pub, err := p2p.PubFromPeerID(pid)
		if err != nil {
			_ = raw.Reset()
			return
		}
		if !n.store.IsContact(pub) && (raw.Protocol() != p2p.ProtoContact || !n.strangers.allow(time.Now())) {
			_ = raw.Reset()
			return
		}
		s.ExtendDeadline()
		if err := serve(s, pub); err != nil && !errors.Is(err, filex.ErrWeDeclined) {
			slog.Debug("stream ended", "proto", raw.Protocol(), "peer", pid.ShortString(), "err", err)
			_ = raw.Reset()
			return
		}
		_ = raw.Close()
	}
}

func (n *Node) serveContact(s stream, pub []byte) error {
	env, err := wire.ReadMessage(s)
	if err != nil {
		return err
	}
	req, err := wire.Expect[wire.InviteRedeem](env)
	if err != nil {
		return err
	}
	ok, err := n.store.Redeem(n.life, req.Secret, pub, time.Now())
	if err != nil {
		return err
	}
	if ok {
		// A new contact gets the name it suggested; an existing one keeps the user's name (research V2).
		name, suggested := "", false
		if !n.store.IsContact(pub) {
			name, suggested = n.store.UniqueName(req.Name, pub), true
		}
		if err := n.store.Put(n.life, store.Contact{Pub: pub, Name: name, Hints: req.Hints, NameSuggested: suggested}); err != nil {
			return err
		}
		c, _ := n.store.Get(pub)
		n.events.emit("contact.added", Event{"contact": n.View(c)})
	}
	res := &wire.InviteResult{OK: ok}
	if ok { // the name goes only to someone who held a valid invite
		res.Name = n.store.ProfileName()
	}
	reply, err := wire.NewEnvelope(res)
	if err != nil {
		return err
	}
	return wire.WriteMessage(s, reply)
}

func (n *Node) serveChat(s stream, pub []byte) error {
	n.showedUp(pub) // the contact is online and reached us: our pending messages for it can go now
	return chat.ServeLog(s, isLog(s), func(id []byte, b wire.Body) error {
		s.ExtendDeadline()
		if !n.chatBudgets.allow(pub, bodyLen(b), time.Now()) {
			return errors.New("node: above the contact's chat budget")
		}
		if free, known := n.freeSpace(n.cfg.DataDir); known && free < chatDiskReserve {
			return errors.New("node: not enough disk space for messages")
		}
		return n.receive(pub, id, b)
	}, func(hints []string) {
		// The contact's own current addresses (spec §5.2) replace the stored ones.
		if changed, err := n.store.SetHints(n.life, pub, hints); err == nil && changed {
			slog.Debug("contact addresses updated", "count", len(hints)) // never the addresses
		}
		if pid, err := p2p.PeerIDFromPub(pub); err == nil && n.onion != nil {
			if addrs, err := p2p.AddrsFor(pid, hints); err == nil {
				go n.leaveTor(n.life, pid, addrs)
			}
		}
	})
}

// bodyLen is what a message or event counts against the contact's chat budget, on top of the 256 bytes each costs.
func bodyLen(b wire.Body) int {
	switch b := b.(type) {
	case *wire.ChatMsg:
		return len(b.Text)
	case *wire.Text:
		return len(b.Text)
	case *wire.Edit:
		return len(b.Text)
	case *wire.React:
		return len(b.Emoji)
	}
	return 0
}

// hasRoom reports whether the downloads volume keeps its reserve after size more bytes.
func (n *Node) hasRoom(size uint64) bool {
	free, known := n.freeSpace(n.cfg.Downloads)
	return !known || (free >= diskReserve && free-diskReserve >= size)
}

func (n *Node) serveFilex(s stream, pub []byte) error {
	env, err := wire.ReadMessage(s)
	if err != nil {
		return err
	}
	if filex.IsShareRequest(env.T) {
		return n.serveShare(s, pub, env)
	}
	v3 := s.proto() == p2p.ProtoFilex3
	// On a 0.3.0 stream the offer is the 0.3.0 one, and on a 0.2.0 stream the 0.2.0 one (spec §5.7).
	if want := map[bool]uint64{false: wire.TypeFileOffer, true: wire.TypeFileOffer3}[v3]; env.T != want {
		return fmt.Errorf("%w: offer type %d on %s", filex.ErrProtocol, env.T, s.proto())
	}
	offer, media, err := wire.ReadOffer(env)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(n.cfg.Downloads, 0o700); err != nil {
		return err
	}
	if done, err := n.alreadyHere(s, pub, offer, media); done || err != nil {
		return err
	}
	tid := randHex(8)
	nid, _ := identity.NodeIDOf(pub) //nolint:errcheck // pub came from a verified peer ID
	who := identity.Short(nid)
	wait := slotWait
	if offer.Size > n.cfg.AutoAccept && offer.Size <= n.cfg.MaxFileSize {
		if !n.hasRoom(offer.Size) { // before asking the user for nothing
			return fmt.Errorf("%w: not enough disk space", filex.ErrBusy)
		}
		done, ok := n.admitOffer(pub)
		if !ok {
			return fmt.Errorf("%w: too many offers wait for the user", filex.ErrBusy)
		}
		accepted := n.askUser(s, tid, pub, offer)
		done()
		if !accepted {
			n.events.emit("file.failed", Event{"transfer": tid, "direction": "in", "contact": who})
			n.partials(pub).forget(offer) // a declined file isn't resumed (spec §5.7)
			return filex.Decline(s, offer, "the user declined or did not answer")
		}
		wait = acceptedWait
		s.WaitDeadline(acceptedWait + streamTimeout)
	}
	// Busy or short of disk space is not "declined": the stream ends without an answer, and the sender tries later.
	release, ok := n.admitWithin(pub, wait)
	if !ok {
		return fmt.Errorf("%w: too many transfers at once", filex.ErrBusy)
	}
	defer release()
	if !n.hasRoom(offer.Size) {
		return fmt.Errorf("%w: not enough disk space", filex.ErrBusy)
	}
	s.ExtendDeadline()
	// The file becomes an item of the conversation, like a message (local-api.md), before the sender hears that it
	// is done: "delivered" means recorded.
	var item store.Message
	var got store.ReceivedFile
	var bye *filex.Goodbye
	heard := func() {} // ends the wait below for this file
	defer func() { heard() }()
	saving := func(path string) (err error) {
		heard = n.goodbyes.begin(goodbyeKey(pub, offer))
		got, err = n.store.ExpectFile(n.life, pub, offered(offer), path, time.Now())
		return err
	}
	keep := func(path string) error {
		if n.cfg.saved != nil {
			if err := n.cfg.saved(path); err != nil {
				return err
			}
		}
		bye = filex.ListenForClose(s)
		m, f, err := n.recordFile(pub, offer, media, tid, path)
		if err != nil {
			slog.Warn("could not record a received file; not confirming it", "err", err)
			return err
		}
		item, got = m, f
		bye.Mark()
		return nil
	}
	var parts filex.Partials
	if v3 { // only a 0.3.0 sender waits for FILE_DONE after a resumed transfer
		parts = n.partials(pub)
	}
	_, _, err = filex.ReceiveOfferWith(s, offer, n.cfg.Downloads, filex.Receiver{
		MaxSize: n.cfg.MaxFileSize, Saving: saving, Keep: keep, Parts: parts,
		Progress: func(done, total uint64) {
			n.events.emit("file.progress", Event{"transfer": tid, "direction": "in", "done": done, "total": total})
		},
	})
	if err != nil && !errors.Is(err, filex.ErrDoneNotSent) {
		if got.Unrecorded { // nothing is at the path
			if err := n.store.Heard(n.life, got); err != nil {
				slog.Debug("could not forget a received file", "err", err)
			}
		}
		n.events.emit("file.failed", Event{"transfer": tid, "direction": "in", "contact": who})
		return err
	}
	n.announceFile(pub, item)
	release() // the contact's next file needn't wait for this one's end
	if err == nil {
		n.goodbye(s, bye, got)
	}
	return err
}

// recordFile stores the item of a received file that is at path. It takes the offer's file_id, as the sender's item
// does, so reactions and replies can name it (app-protocol §5.6); an ID that is already taken here gets a fresh one
// instead, and that file just can't be named.
func (n *Node) recordFile(
	pub []byte, offer *wire.FileOffer, media *wire.Media, tid, path string,
) (item store.Message, got store.ReceivedFile, err error) {
	id := bytes.Clone(offer.FileID)
	if _, err := n.store.GetMessage(n.life, pub, id); !errors.Is(err, store.ErrNoMessage) {
		id = make([]byte, 16)
		if _, err := rand.Read(id); err != nil {
			return item, got, err
		}
	}
	item = store.Message{
		ID: id, Contact: pub, SentAtMS: uint64(time.Now().UnixMilli()), State: store.StateReceived, //nolint:gosec // wall clock is after 1970
		File: &store.File{Name: filepath.Base(path), Size: offer.Size, Path: path, Transfer: tid},
	}
	if media != nil { // the sender's hints (spec §5.7); apps still read the bytes to show it
		item.File.Kind, item.File.DurationMS = kindName(media.Kind), media.DurationMS
	}
	got, err = n.store.AddReceivedFile(n.life, item, offered(offer), time.Now())
	return item, got, err
}

// announceFile tells the clients about a received file that was just recorded.
func (n *Node) announceFile(pub []byte, item store.Message) {
	n.events.emit("file.done", Event{
		"transfer": item.File.Transfer, "direction": "in", "contact": shortOf(pub), "name": item.File.Name,
		"size": item.File.Size, "path": item.File.Path, "id": hex.EncodeToString(item.ID),
	})
	name := ""
	if c, ok := n.store.Get(pub); ok {
		name = c.Name
	}
	// Reactions and replies' events that came before the file apply now, as for a message.
	if early, err := n.store.TakeOrphans(n.life, pub, item.ID); err == nil {
		for _, e := range early {
			if m, out, err := n.store.Apply(n.life, e, true); err == nil && out == store.Applied {
				item = m
			}
		}
	}
	n.events.emit("chat.message", Event{"message": Message{item}.Public(), "name": name, "unread": n.unread(pub)})
}

// PeerID is the node's libp2p peer ID (for tests and diagnostics).
func (n *Node) PeerID() peer.ID { return n.host.ID() }
