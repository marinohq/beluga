package node

import (
	"context"
	"log/slog"
	"net"
	"path/filepath"
	"slices"
	"time"

	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	ma "github.com/multiformats/go-multiaddr"

	"github.com/marinohq/beluga/beluga-go/internal/onion"
	"github.com/marinohq/beluga/beluga-go/internal/p2p"
)

// runOnion starts tor and publishes this node's onion service, so a contact anywhere can reach it with nothing set
// up (ADR 0018, the last route). The address goes in invites and HINTS. A tor that ends is started again, with a
// pause that grows up to ten minutes.
func (n *Node) runOnion(ctx context.Context) {
	defer close(n.onionDone)
	wait := 5 * time.Second
	for ctx.Err() == nil {
		started := time.Now()
		if err := n.serveOnion(ctx); err != nil && ctx.Err() == nil {
			slog.Debug("onion route down", "err", err)
		}
		if time.Since(started) > 10*time.Minute {
			wait = 5 * time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = min(2*wait, 10*time.Minute)
	}
}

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
	socks := tor.Socks()
	n.onion.SetRoute(&p2p.OnionRoute{ID: svc.ID, Listener: l, Dial: func(ctx context.Context, id string, port int) (net.Conn, error) {
		return onion.DialSocks(ctx, socks, id+".onion", port)
	}})
	defer n.onion.SetRoute(nil)
	addr, err := p2p.OnionAddr(svc.ID, p2p.OnionPort)
	if err != nil {
		return err
	}
	if err := n.host.Network().Listen(addr); err != nil {
		return err
	}
	slog.Info("reachable through tor") // never the address: it names this node
	n.addrsChanged()
	select {
	case <-ctx.Done():
	case <-tor.Done():
	}
	return nil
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
