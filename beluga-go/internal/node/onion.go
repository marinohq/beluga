package node

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/libp2p/go-libp2p/core/event"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	ma "github.com/multiformats/go-multiaddr"

	"github.com/marinohq/beluga/beluga-go/internal/onion"
	"github.com/marinohq/beluga/beluga-go/internal/p2p"
)

// onionIdle is how long the onion service stays up once it is no longer needed (Config.OnionWhenNeeded), so a node
// that keeps losing and finding its relay doesn't start tor over and over.
const onionIdle = 10 * time.Minute

// onionCheck is how often a node with Config.OnionWhenNeeded looks again whether it needs tor.
const onionCheck = 30 * time.Second

// runOnion starts tor and publishes this node's onion service, so a contact anywhere can reach it with nothing set
// up (ADR 0018, the last route). The address goes in invites and HINTS. A tor that ends is started again, with a
// pause that grows up to ten minutes. With Config.OnionWhenNeeded, tor runs only while needOnion says so.
func (n *Node) runOnion(ctx context.Context) {
	defer close(n.onionDone)
	wait := 5 * time.Second
	for ctx.Err() == nil {
		for !n.needOnion() {
			select {
			case <-ctx.Done():
				return
			case <-n.onionWake:
			case <-time.After(onionCheck):
			}
		}
		started := time.Now()
		if err := n.serveOnion(n.whileNeeded(ctx)); err != nil && ctx.Err() == nil {
			slog.Debug("onion route down", "err", err)
		}
		if time.Since(started) > 10*time.Minute {
			wait = 5 * time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-n.onionWake: // an invite wants it now
		case <-time.After(wait):
		}
		wait = min(2*wait, 10*time.Minute)
	}
}

// whileNeeded is ctx, ended once needOnion has said no for onionIdle.
func (n *Node) whileNeeded(ctx context.Context) context.Context {
	if !n.cfg.OnionWhenNeeded {
		return ctx
	}
	ctx, cancel := context.WithCancel(ctx)
	go func() {
		defer cancel()
		last := time.Now()
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(onionCheck):
			}
			if n.needOnion() {
				last = time.Now()
			} else if time.Since(last) >= onionIdle {
				slog.Debug("onion route not needed: tor stops")
				return
			}
		}
	}()
	return ctx
}

// needOnion reports whether this node needs its onion service: always, unless Config.OnionWhenNeeded; then while an
// invite is being made or is live (its redeemer may have no other way in), while it keeps trying someone else's
// invite (the inviter may be reachable only through tor), or while nothing else reaches the node
// from outside: no public address and no relay (ADR 0018, battery).
func (n *Node) needOnion() bool {
	if !n.cfg.OnionWhenNeeded || n.inviting.Load() > 0 || n.store.HasLiveInvite(time.Now()) || len(n.store.Adding()) > 0 {
		return true
	}
	if len(n.relayHints()) > 0 {
		return false
	}
	return !slices.ContainsFunc(n.host.Addrs(), func(a ma.Multiaddr) bool { return p2p.Announced(a) })
}

// onionForInvite makes sure an invite made now holds the onion address: it wakes tor if it sleeps and waits for it,
// at most onionInviteWait (about 3 s with a recent consensus, 7 s without; measured).
func (n *Node) onionForInvite(ctx context.Context) {
	if n.onion == nil || n.onionReady.Load() {
		return
	}
	n.inviting.Add(1) // until the invite is stored, needOnion has nothing else to go by
	defer n.inviting.Add(-1)
	select {
	case n.onionWake <- struct{}{}:
	default:
	}
	ctx, cancel := context.WithTimeout(ctx, onionInviteWait)
	defer cancel()
	for !n.onionReady.Load() {
		select {
		case <-ctx.Done():
			return // the invite goes out without it: the other routes are in it
		case <-time.After(100 * time.Millisecond):
		}
	}
}

const onionInviteWait = 20 * time.Second

func (n *Node) serveOnion(ctx context.Context) error {
	startCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	tor, err := onion.Start(startCtx, n.cfg.Tor, filepath.Join(n.cfg.DataDir, "tor"))
	cancel()
	if err != nil {
		return err
	}
	defer tor.Stop()
	var lc net.ListenConfig
	l, err := lc.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer func() { _ = l.Close() }()
	svc, err := tor.Control().AddOnion(ctx, n.store.OnionKey(ctx), p2p.OnionPort, l.Addr().String())
	if err != nil {
		return err
	}
	if err := n.store.SetOnionKey(ctx, svc.Key); err != nil {
		return err
	}
	n.onion.SetRoute(&p2p.OnionRoute{ID: svc.ID, Listener: l, Dial: func(ctx context.Context, id string, port int) (net.Conn, error) {
		return onion.DialSocks(ctx, tor.Socks(), id+".onion", port)
	}})
	defer n.onion.SetRoute(nil)
	addr, err := p2p.OnionAddr(svc.ID, p2p.OnionPort)
	if err != nil {
		return err
	}
	if err := n.host.Network().Listen(addr); err != nil {
		return err
	}
	n.onionReady.Store(true)
	defer n.onionReady.Store(false)
	n.tor.Store(tor)
	defer n.tor.Store(nil)
	slog.Info("reachable through tor") // never the address: it names this node
	n.addrsChanged()
	return n.watchOnion(ctx, onionWatch{
		done:    tor.Done(),
		moved:   n.netMoved(ctx),
		every:   onionCheckEvery,
		soon:    onionCheckSoon,
		reach:   func(ctx context.Context) error { return reachSelf(ctx, tor.Socks(), svc.ID) },
		renet:   tor.Renetwork,
		publish: func(ctx context.Context) error { return republish(ctx, tor.Control(), svc, l.Addr().String()) },
	})
}

// How often a running onion service checks that it can be reached, and how soon after a failed check or a network
// change it looks again. One check is one connection through tor, about 2 s once tor has circuits.
const (
	onionCheckEvery = 5 * time.Minute
	onionCheckSoon  = time.Minute
	onionCheckDial  = 2 * time.Minute
)

// errOnionStale ends serveOnion so runOnion starts tor again: the onion service stayed unreachable after it was
// published again.
var errOnionStale = errors.New("node: onion service unreachable")

// onionWatch is what watchOnion needs from a running tor, so a test can stand in for it.
type onionWatch struct {
	done        <-chan struct{} // tor ended
	moved       <-chan struct{} // this device moved to another network
	every, soon time.Duration
	reach       func(context.Context) error // connect to this node's own onion service, as a contact would
	renet       func(context.Context) error // tor drops its connections and builds new ones
	publish     func(context.Context) error // the onion service again, same address, new introduction points
}

// watchOnion keeps this node's onion service reachable while tor runs. Tor can keep an onion service published
// whose introduction circuits died (the carrier's NAT dropped them, or the phone changed networks), and then nobody
// gets in until the app restarts. So: after a network change tor rebuilds its connections at once; every few
// minutes the node reaches its own onion address; after two failures in a row it publishes the address again, and
// after a third it returns errOnionStale, so tor starts over.
func (n *Node) watchOnion(ctx context.Context, w onionWatch) error {
	check := time.NewTimer(w.every)
	defer check.Stop()
	fails := 0
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-w.done:
			return nil
		case <-w.moved:
			slog.Debug("network changed: tor builds new connections")
			if err := w.renet(ctx); err != nil {
				slog.Debug("tor renetwork", "err", err)
			}
			check.Reset(w.soon)
		case <-check.C:
			rctx, cancel := context.WithTimeout(ctx, onionCheckDial)
			err := w.reach(rctx)
			cancel()
			switch {
			case ctx.Err() != nil:
				return nil
			case err == nil:
				fails = 0
				check.Reset(w.every)
				continue
			}
			fails++
			slog.Info("own onion address not reachable", "why", onionWhy(err), "times", fails)
			switch fails {
			case 1:
			case 2:
				if err := w.publish(ctx); err != nil {
					slog.Debug("publish the onion service again", "err", err)
				}
			default:
				return errOnionStale
			}
			check.Reset(w.soon)
		}
	}
}

// reachSelf connects to this node's own onion service through tor, the way a contact would, and hangs up.
func reachSelf(ctx context.Context, socks, id string) error {
	c, err := onion.DialSocks(ctx, socks, id+".onion", p2p.OnionPort)
	if err != nil {
		return err
	}
	return c.Close()
}

// republish takes the onion service down and publishes it again under the same key: tor picks new introduction
// points and uploads a new descriptor. The address stays the same, so invites and contacts' hints keep working.
func republish(ctx context.Context, c *onion.Control, svc onion.Service, target string) error {
	if err := c.DelOnion(ctx, svc.ID); err != nil {
		return err
	}
	_, err := c.AddOnion(ctx, svc.Key, p2p.OnionPort, target)
	return err
}

// netMoved signals when this device's addresses change: its interfaces, or the ones the app passes in
// (SetLocalIPs, as Android doesn't let Go list them). It looks when libp2p reports new addresses or the app passes
// new ones, and every onionCheck otherwise.
func (n *Node) netMoved(ctx context.Context) <-chan struct{} {
	out := make(chan struct{}, 1)
	var libp2pMoved <-chan any
	sub, err := n.host.EventBus().Subscribe(new(event.EvtLocalAddressesUpdated))
	if err == nil {
		libp2pMoved = sub.Out()
	}
	go func() {
		if sub != nil {
			defer func() { _ = sub.Close() }()
		}
		look := time.NewTicker(onionCheck)
		defer look.Stop()
		where := n.netKey()
		const none = "|" // no address known yet: a phone's app passes them in just after the node starts
		for {
			select {
			case <-ctx.Done():
				return
			case _, ok := <-libp2pMoved:
				if !ok {
					libp2pMoved = nil
					continue
				}
			case <-n.localIPsMoved:
			case <-look.C:
			}
			if now := n.netKey(); now != where {
				was := where
				where = now
				if was == none {
					continue // the first addresses, not a move
				}
				select {
				case out <- struct{}{}:
				default:
				}
			}
		}
	}()
	return out
}

// netKey names this device's current addresses: interfaces Go can list, and the ones the app passed in.
func (n *Node) netKey() string {
	n.mu.Lock()
	ips := make([]string, 0, len(n.localIPs))
	for _, ip := range n.localIPs {
		ips = append(ips, ip.String())
	}
	n.mu.Unlock()
	slices.Sort(ips)
	return ownAddrs() + "|" + strings.Join(ips, " ")
}

// addrsChanged sends this node's new addresses to every contact connected now.
func (n *Node) addrsChanged() {
	for _, c := range n.store.Contacts() {
		if pid, err := p2p.PeerIDFromPub(c.Pub); err == nil && n.host.Network().Connectedness(pid) == network.Connected {
			go n.tellHints(n.life, pid)
		}
	}
}

// onionOnly reports whether every connection to pid goes through tor.
func (n *Node) onionOnly(pid peer.ID) bool {
	conns := n.host.Network().ConnsToPeer(pid)
	for _, c := range conns {
		if !p2p.IsOnion(c.RemoteMultiaddr()) {
			return false
		}
	}
	return len(conns) > 0
}

// leaveTor moves a contact reached only through tor to a direct connection when one of its other addresses answers,
// then closes the tor ones: Tor carries a first contact, not the chat (ADR 0018).
func (n *Node) leaveTor(ctx context.Context, pid peer.ID, addrs []ma.Multiaddr) {
	direct := slices.DeleteFunc(slices.Clone(addrs), p2p.IsOnion)
	if len(direct) == 0 || !n.onionOnly(pid) {
		return
	}
	ctx, cancel := context.WithTimeout(network.WithForceDirectDial(ctx, "leave tor"), 30*time.Second)
	defer cancel()
	n.host.Peerstore().AddAddrs(pid, direct, time.Hour)
	if err := n.host.Connect(ctx, peer.AddrInfo{ID: pid, Addrs: direct}); err != nil {
		slog.Debug("no direct route", "err", err)
		return // nothing faster: stay on tor
	}
	// New streams take the direct connection now (libp2p prefers one that isn't proxied). The tor ones close once
	// what runs on them has finished, so a message or a file in flight isn't cut off.
	for _, c := range n.host.Network().ConnsToPeer(pid) {
		if p2p.IsOnion(c.RemoteMultiaddr()) {
			go closeWhenIdle(ctx, c)
		}
	}
}

// closeWhenIdle closes c once it carries no stream, or after torDrain.
func closeWhenIdle(ctx context.Context, c network.Conn) {
	ctx, cancel := context.WithTimeout(ctx, torDrain)
	defer cancel()
	for len(c.GetStreams()) > 0 && ctx.Err() == nil {
		select {
		case <-ctx.Done():
		case <-time.After(250 * time.Millisecond):
		}
	}
	_ = c.Close()
}

// torDrain bounds how long a tor connection stays open for its last streams once a direct one is up.
const torDrain = 2 * time.Minute
