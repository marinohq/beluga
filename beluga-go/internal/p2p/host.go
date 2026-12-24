package p2p

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"

	"github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/protocol"
	"github.com/libp2p/go-libp2p/p2p/host/observedaddrs"
	rcmgr "github.com/libp2p/go-libp2p/p2p/host/resource-manager"
	"github.com/libp2p/go-libp2p/p2p/net/swarm"
	relayv2 "github.com/libp2p/go-libp2p/p2p/protocol/circuitv2/relay"
	"github.com/libp2p/go-libp2p/p2p/security/noise"
	quic "github.com/libp2p/go-libp2p/p2p/transport/quic"
	"github.com/libp2p/go-libp2p/p2p/transport/tcp"
	ma "github.com/multiformats/go-multiaddr"
	manet "github.com/multiformats/go-multiaddr/net"

	"github.com/marinohq/beluga/beluga-go/internal/identity"
)

// App protocol IDs (spec/app-protocol.md §5).
const (
	ProtoContact protocol.ID = "/beluga/contact/0.2.0"
	ProtoChat    protocol.ID = "/beluga/chat/0.2.0"
	ProtoChatLog protocol.ID = "/beluga/chat/0.3.0" // the conversation log (spec §5.6)
	ProtoFilex   protocol.ID = "/beluga/filex/0.2.0"
	ProtoFilex3  protocol.ID = "/beluga/filex/0.3.0" // resume, and what a file is (spec §5.7)
	ProtoProfile protocol.ID = "/beluga/profile/0.1.0"
)

// DefaultListen listens on TCP and QUIC on all interfaces, IPv4 and IPv6, port 7401. Phones on mobile data and many
// home connections have a public IPv6 address but none in IPv4 (ADR 0018). A host without IPv6 still starts: libp2p
// fails only when no address can be listened on.
var DefaultListen = []string{
	"/ip4/0.0.0.0/tcp/7401", "/ip4/0.0.0.0/udp/7401/quic-v1",
	"/ip6/::/tcp/7401", "/ip6/::/udp/7401/quic-v1",
}

// ErrHint reports an invite hint that is not a usable libp2p address for the expected peer.
var ErrHint = errors.New("p2p: bad hint")

// Relay service scopes (ADR 0005).
const (
	RelayOff      = ""
	RelayContacts = "contacts"
	RelayAny      = "any"
)

// Config selects what the host listens on and how it gets past NATs (P3, ADR 0005).
type Config struct {
	Listen []string
	// PortMap asks the local router to forward a port (UPnP / NAT-PMP).
	PortMap bool
	// RelayService is RelayOff (default), RelayContacts or RelayAny.
	RelayService string
	// IsContact decides who a contacts-only relay serves. Required unless RelayService is RelayOff.
	IsContact func(peer.ID) bool
	// NoHolePunch turns DCUtR off, so the testbed can measure relay-only against hole punching.
	NoHolePunch bool
	// BehindNAT skips reachability detection and treats the node as private from the start, so it
	// reserves relay slots at once (the testbed sets it; AutoNAT decides otherwise).
	BehindNAT bool
	// Onion, if set, adds the Tor onion transport (ADR 0018); it carries nothing until it gets a route.
	Onion *Onion
	// SmallDevice keeps what connections may claim at libp2p's smallest limits (smallLimits).
	SmallDevice bool
}

func init() {
	// libp2p advertises an observed public address only once 4 distinct peers report it, which suits the public IPFS
	// network. A Beluga node talks only to contacts: behind a NAT it may have one observer, its relay contact, and
	// would never learn its own public address, so DCUtR would have nothing to punch with. One authenticated observer
	// is enough here; a lying contact can only make one dial attempt fail (docs/threat-model.md).
	observedaddrs.ActivationThresh = 1
}

// contactsACL lets only contacts reserve a slot or open a circuit through this relay, so the relay's
// view of IP addresses and timing stays inside the user's own circle.
type contactsACL struct{ isContact func(peer.ID) bool }

func (a contactsACL) AllowReserve(p peer.ID, _ ma.Multiaddr) bool { return a.isContact(p) }
func (a contactsACL) AllowConnect(src peer.ID, _ ma.Multiaddr, dest peer.ID) bool {
	return a.isContact(src) && a.isContact(dest)
}

// smallLimits are libp2p's base limits: 64 incoming connections and 128 MiB for all connections together. By default
// they grow with the machine's memory, to over 1 GiB on a phone with 8 GB, where the system ends an app long before
// that. Contacts are far below either; strangers who know the address are who this stops.
func smallLimits() rcmgr.ConcreteLimitConfig {
	limits := rcmgr.DefaultLimits
	libp2p.SetDefaultServiceLimits(&limits)
	return limits.Scale(0, 0)
}

// NewHost builds the libp2p host for id: Noise security, TCP and QUIC, yamux (the default muxer),
// the Circuit Relay v2 client and DCUtR hole punching. Port mapping and the relay service follow cfg.
// Reservations are made by the node, with contacts only (internal/node/relay.go): libp2p's AutoRelay
// would drop relays that only have private addresses, which is what most contacts' machines have.
func NewHost(id *identity.Identity, cfg Config) (host.Host, error) {
	priv, err := crypto.UnmarshalEd25519PrivateKey(id.PrivateKey())
	if err != nil {
		return nil, fmt.Errorf("p2p: host key: %w", err)
	}
	listen := cfg.Listen
	if len(listen) == 0 {
		listen = DefaultListen
	}
	opts := []libp2p.Option{
		libp2p.Identity(priv),
		libp2p.ListenAddrStrings(listen...),
		libp2p.Security(noise.ID, noise.New),
		libp2p.Transport(tcp.NewTCPTransport),
		libp2p.Transport(quic.NewTransport),
		libp2p.EnableRelay(),
		libp2p.UserAgent("beluga"), // the default names the build
		libp2p.AddrsFactory(announced),
		libp2p.MultiaddrResolver(noDNS{}),
	}
	if !cfg.NoHolePunch {
		opts = append(opts, libp2p.EnableHolePunching())
	}
	if cfg.Onion != nil {
		opts = append(opts, libp2p.Transport(cfg.Onion.constructor), libp2p.SwarmOpts(swarm.WithDialRanker(onionLast)))
	}
	if cfg.SmallDevice {
		mgr, err := rcmgr.NewResourceManager(rcmgr.NewFixedLimiter(smallLimits()))
		if err != nil {
			return nil, fmt.Errorf("p2p: connection limits: %w", err)
		}
		opts = append(opts, libp2p.ResourceManager(mgr))
	}
	if cfg.PortMap {
		opts = append(opts, libp2p.NATPortMap())
	}
	if cfg.BehindNAT {
		opts = append(opts, libp2p.ForceReachabilityPrivate())
	}
	var relayOpts []relayv2.Option
	switch cfg.RelayService {
	case RelayOff:
	case RelayContacts:
		if cfg.IsContact == nil {
			return nil, errors.New("p2p: contacts-only relay needs IsContact")
		}
		// Contacts get unlimited circuits, so chat and files work through the relay.
		relayOpts = []relayv2.Option{relayv2.WithACL(contactsACL{cfg.IsContact}), relayv2.WithInfiniteLimits()}
		opts = append(opts, libp2p.EnableNATService())
	case RelayAny:
		// Strangers get libp2p's default limits (2 minutes, 128 KiB): enough to hole punch, not to stream files.
		relayOpts = []relayv2.Option{}
		opts = append(opts, libp2p.EnableNATService())
	default:
		return nil, fmt.Errorf("p2p: unknown relay scope %q", cfg.RelayService)
	}
	h, err := libp2p.New(opts...)
	if err != nil {
		return nil, fmt.Errorf("p2p: new host: %w", err)
	}
	if relayOpts == nil {
		return h, nil
	}
	// Started directly rather than with libp2p.EnableRelayService, which waits until AutoNAT reports the
	// host as public. A user who turned relaying on wants it now, including for contacts on the same LAN.
	rl, err := relayv2.New(h, relayOpts...)
	if err != nil {
		_ = h.Close()
		return nil, fmt.Errorf("p2p: relay service: %w", err)
	}
	return relayHost{Host: h, relay: rl}, nil
}

// relayHost stops the relay service together with the host.
type relayHost struct {
	host.Host
	relay *relayv2.Relay
}

func (h relayHost) Close() error { return errors.Join(h.relay.Close(), h.Host.Close()) }

// noDNS refuses to look up names in addresses. Beluga's own hints never hold one (AddrsFor), but libp2p also learns
// addresses from peers (identify, the DHT), and a name in them would show this node to a DNS server of their choice.
type noDNS struct{}

var errDNS = errors.New("p2p: names in addresses are not looked up")

func (noDNS) ResolveDNSAddr(context.Context, peer.ID, ma.Multiaddr, int, int) ([]ma.Multiaddr, error) {
	return nil, errDNS
}

func (noDNS) ResolveDNSComponent(context.Context, ma.Multiaddr, int) ([]ma.Multiaddr, error) {
	return nil, errDNS
}

// announced keeps the addresses that anyone may learn: libp2p tells them to every peer that connects (identify),
// contact or not. Addresses of the local network, of VPNs and of virtual machines say where the user is and what runs
// there, and a stranger can't use them. Contacts get them in invites and HINTS, over authenticated streams (Hints).
func announced(addrs []ma.Multiaddr) []ma.Multiaddr {
	return slices.DeleteFunc(slices.Clone(addrs), func(a ma.Multiaddr) bool { return !Announced(a) })
}

// Announced reports whether identify may name a.
func Announced(a ma.Multiaddr) bool {
	ip, err := manet.ToIP(a)
	return err == nil && publicIP(ip) && manet.IsPublicAddr(a)
}

var nat64 = mustCIDR("64:ff9b::/96")

func publicIP(ip net.IP) bool {
	if ip.To4() == nil && nat64.Contains(ip) {
		ip = net.IP(ip[12:])
	}
	return !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() && !ip.IsUnspecified() && !cgnat.Contains(ip) &&
		!fromMAC(ip)
}

// fromMAC reports an IPv6 address whose interface ID is built from the network card's MAC address (modified EUI-64:
// ff:fe in the middle). It names the device on every network it joins, so it is never announced or put in a hint;
// systems that use one also have a temporary or stable-privacy address, which serves instead.
func fromMAC(ip net.IP) bool {
	ip16 := ip.To16()
	return ip.To4() == nil && ip16 != nil && ip16[11] == 0xff && ip16[12] == 0xfe
}

// AllAddrs returns the host's own addresses, including those announced leaves out. Only for contacts.
func AllAddrs(h host.Host) []ma.Multiaddr {
	out := h.Addrs()
	if r, ok := h.(relayHost); ok {
		h = r.Host
	}
	if all, ok := h.(interface{ AllAddrs() []ma.Multiaddr }); ok {
		public := announced(all.AllAddrs())
		for _, a := range all.AllAddrs() {
			// Public ones are in Addrs already, minus those known to be unreachable.
			if !ma.Contains(public, a) && !ma.Contains(out, a) {
				out = append(out, a)
			}
		}
	}
	return out
}

// PeerIDFromPub returns the libp2p peer ID for an Ed25519 public key.
func PeerIDFromPub(pub []byte) (peer.ID, error) {
	if len(pub) != ed25519.PublicKeySize {
		return "", fmt.Errorf("p2p: public key must be %d bytes", ed25519.PublicKeySize)
	}
	k, err := crypto.UnmarshalEd25519PublicKey(pub)
	if err != nil {
		return "", fmt.Errorf("p2p: public key: %w", err)
	}
	return peer.IDFromPublicKey(k)
}

// PubFromPeerID extracts the Ed25519 public key embedded in an identity-hashed peer ID.
func PubFromPeerID(id peer.ID) ([]byte, error) {
	k, err := id.ExtractPublicKey()
	if err != nil {
		return nil, fmt.Errorf("p2p: peer key: %w", err)
	}
	if k.Type() != crypto.Ed25519 {
		return nil, errors.New("p2p: peer key is not Ed25519")
	}
	return k.Raw()
}

// Hints returns the host's addresses as /…/p2p/<id> strings for invites and INVITE_REDEEM,
// at most max entries of at most maxLen bytes. local are the device's own IP addresses when the host can't list them
// itself (Android 11+ refuses the netlink calls libp2p uses): each listener on all interfaces gives one address per
// local IP of its family.
func Hints(h host.Host, maxN, maxLen int, local ...net.IP) []string {
	self, err := ma.NewComponent("p2p", h.ID().String())
	if err != nil {
		return nil
	}
	all := AllAddrs(h)
	for _, a := range expandListen(h.Network().ListenAddresses(), local) {
		if !ma.Contains(all, a) {
			all = append(all, a)
		}
	}
	addrs := RankAddrs(all)
	out := []string{}
	for _, a := range addrs {
		if ip, err := manet.ToIP(a); err == nil && fromMAC(ip) {
			continue
		}
		s := a.Encapsulate(self).String()
		if len(s) <= maxLen && len(out) < maxN {
			out = append(out, s)
		}
	}
	return out
}

// MaxLocalIPs bounds the device addresses Hints takes (a phone has a few: Wi-Fi, mobile data, VPN, v4 and v6).
const MaxLocalIPs = 16

// expandListen turns listeners on all interfaces (0.0.0.0, ::) into addresses on each of ips of the same family.
// Loopback, link-local, unspecified and MAC-derived addresses (fromMAC) are left out.
func expandListen(listen []ma.Multiaddr, ips []net.IP) []ma.Multiaddr {
	var out []ma.Multiaddr
	for _, ip := range ips[:min(len(ips), MaxLocalIPs)] {
		if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast() || fromMAC(ip) {
			continue
		}
		v4 := ip.To4() != nil
		for _, l := range listen {
			lip, err := manet.ToIP(l)
			if err != nil || !lip.IsUnspecified() || (lip.To4() != nil) != v4 {
				continue
			}
			proto := ma.P_IP6
			if v4 {
				proto = ma.P_IP4
			}
			first, rest := ma.SplitFirst(l)
			if first == nil || first.Protocol().Code != proto {
				continue
			}
			c, err := ma.NewComponent(first.Protocol().Name, ip.String())
			if err != nil {
				continue
			}
			out = append(out, ma.Multiaddr{*c}.Encapsulate(rest))
		}
	}
	return out
}

var (
	cgnat = mustCIDR("100.64.0.0/10")
	// default subnets of local virtual bridges: Docker, libvirt, Podman. Nobody else can reach them.
	bridges = []*net.IPNet{mustCIDR("172.17.0.0/16"), mustCIDR("192.168.122.0/24"), mustCIDR("10.88.0.0/16")}
)

func mustCIDR(s string) *net.IPNet {
	_, n, err := net.ParseCIDR(s)
	if err != nil {
		panic(err)
	}
	return n
}

func virtualBridge(ip net.IP) bool {
	for _, b := range bridges {
		if b.Contains(ip) {
			return true
		}
	}
	return false
}

// RankAddrs orders a node's addresses by how likely a contact can use them, for the hints in invites and HINTS:
// the best address of each kind first (public IPv4, global IPv6, private IPv4, Tailscale/carrier NAT, relayed), then one address
// for each other IP, then the other transports for the same
// IPs. Loopback and link-local addresses are dropped when anything better exists, and the default subnets of virtual bridges
// (Docker, libvirt, Podman) go last. Each hint repeats the 52-character peer ID, so a short, good list keeps invite links and
// QR codes small.
func RankAddrs(addrs []ma.Multiaddr) []ma.Multiaddr {
	score := func(a ma.Multiaddr) int {
		if _, err := a.ValueForProtocol(ma.P_CIRCUIT); err == nil {
			return 40
		}
		if _, err := a.ValueForProtocol(ma.P_ONION3); err == nil {
			return 55 // reaches the node from anywhere, slowly: after the LAN and Tailscale, inside a 4-hint invite
		}
		ip, err := manet.ToIP(a)
		if err != nil {
			return 10
		}
		switch {
		case ip.IsLoopback():
			return -20
		case ip.IsLinkLocalUnicast():
			return -10
		case virtualBridge(ip):
			return 0
		case cgnat.Contains(ip): // shared address space: Tailscale and carrier NAT, reachable only within them
			return 60
		case ip.To4() != nil && ip.IsPrivate():
			return 70
		case ip.To4() != nil:
			return 80
		case ip.IsPrivate():
			return 30
		default: // global IPv6: reachable across networks, often the only public address a phone or home has
			return 75
		}
	}
	type ranked struct {
		a     ma.Multiaddr
		s     int
		ip    string
		quic  bool
		first bool
	}
	rs := make([]ranked, 0, len(addrs))
	seen := map[string]bool{}
	best := -100
	for _, a := range addrs {
		r := ranked{a: a, s: score(a)}
		if ip, err := manet.ToIP(a); err == nil {
			r.ip = ip.String()
		}
		_, qerr := a.ValueForProtocol(ma.P_QUIC_V1)
		r.quic = qerr == nil
		if !IsOnion(a) { // an onion address alone keeps a loopback-only node's addresses (tests, testbed)
			best = max(best, r.s)
		}
		rs = append(rs, r)
	}
	slices.SortStableFunc(rs, func(x, y ranked) int {
		if x.s != y.s {
			return y.s - x.s
		}
		if x.quic != y.quic { // TCP first: the Python node and more middleboxes speak it
			if x.quic {
				return 1
			}
			return -1
		}
		return 0
	})
	for i := range rs {
		if rs[i].ip == "" || !seen[rs[i].ip] {
			rs[i].first = true
			seen[rs[i].ip] = true
		}
	}
	// Pass 0 takes the best address of each kind, so a short invite (the apps cut it to 3 or 4) holds every kind of
	// route: a Mac keeps several global IPv6 addresses (stable privacy plus a week of temporary ones), and they used
	// to fill it and push out the LAN address, the one that works when the friend's router drops incoming IPv6.
	kind := map[int]bool{}
	pass := make([]int, len(rs))
	for i, r := range rs {
		switch {
		case !r.first:
			pass[i] = 2
		case !kind[r.s]:
			kind[r.s] = true
		default:
			pass[i] = 1
		}
	}
	out := make([]ma.Multiaddr, 0, len(rs))
	for p := range 3 {
		for i, r := range rs {
			if pass[i] == p && (r.s >= 0 || best < 0) {
				out = append(out, r.a)
			}
		}
	}
	return out
}

// AddrsFor parses the libp2p hints that belong to want. Python `host:port` and Bluetooth hints are
// skipped, and so are names (/dns…): whoever wrote the hint would choose which DNS server sees this node. A multiaddr
// for a different peer is an error.
func AddrsFor(want peer.ID, hints []string) ([]ma.Multiaddr, error) {
	var out []ma.Multiaddr
	for _, h := range hints {
		if !strings.HasPrefix(h, "/") {
			continue
		}
		info, err := peer.AddrInfoFromString(h)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrHint, err)
		}
		if info.ID != want {
			return nil, fmt.Errorf("%w: hint is for another peer", ErrHint)
		}
		for _, a := range info.Addrs {
			if c := a[0].Protocol().Code; c == ma.P_IP4 || c == ma.P_IP6 || c == ma.P_ONION3 {
				out = append(out, a)
			}
		}
	}
	return out, nil
}
