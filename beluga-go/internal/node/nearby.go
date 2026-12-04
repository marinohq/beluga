package node

import (
	"context"
	"crypto/ed25519"
	"crypto/subtle"
	"io"
	"log/slog"
	"time"

	"github.com/libp2p/go-libp2p/core/protocol"

	"github.com/marinohq/beluga/beluga-go/internal/nearby"
	"github.com/marinohq/beluga/beluga-go/internal/p2p"
)

const nearbyHandshake = 10 * time.Second // spec/py-transport.md handshake deadline

// nearbyStream is a nearby connection (Bluetooth, or its TCP emulation) used like a libp2p stream.
type nearbyStream struct {
	*nearby.Conn
	raw io.ReadWriteCloser
}

type deadliner interface{ SetDeadline(time.Time) error }

func setDeadline(rw io.ReadWriteCloser, d time.Duration) {
	if dl, ok := rw.(deadliner); ok {
		_ = dl.SetDeadline(time.Now().Add(d))
	}
}

func (s nearbyStream) ExtendDeadline()              { setDeadline(s.raw, streamTimeout) }
func (s nearbyStream) WaitDeadline(d time.Duration) { setDeadline(s.raw, d) }
func (s nearbyStream) proto() protocol.ID           { return protocol.ID(s.Protocol) }

// startNearby listens on the nearby transport (ADR 0006): the one from the config, or a new one when the user turned
// nearby mode on earlier (nearby.set). A failure of the stored choice is logged, not fatal: the radio may be gone.
func (n *Node) startNearby() error {
	t := n.cfg.Nearby
	if t == nil {
		if !n.store.Settings().Nearby || n.cfg.NewNearby == nil {
			return nil
		}
		if err := n.SetNearby(n.life, true); err != nil {
			slog.Warn("nearby mode could not start", "err", err)
		}
		return nil
	}
	if err := t.Listen(n.acceptNearby); err != nil {
		return err
	}
	n.nearMu.Lock()
	n.near = t
	n.nearMu.Unlock()
	slog.Info("nearby mode on: listening (a Bluetooth adapter stays non-discoverable)")
	return nil
}

// nearbyT is the running nearby transport, nil while nearby mode is off.
func (n *Node) nearbyT() nearby.Transport {
	n.nearMu.Lock()
	defer n.nearMu.Unlock()
	return n.near
}

// Nearby is the nearby.get result: whether nearby mode is on, and whether this node can turn it on at all.
func (n *Node) Nearby() map[string]any {
	n.nearMu.Lock()
	defer n.nearMu.Unlock()
	return map[string]any{"on": n.near != nil, "available": n.near != nil || n.cfg.NewNearby != nil}
}

// SetNearby turns nearby mode on or off while the node runs and remembers the choice for the next start.
func (n *Node) SetNearby(ctx context.Context, on bool) error {
	n.nearMu.Lock()
	defer n.nearMu.Unlock()
	switch {
	case on && n.near == nil:
		if n.cfg.NewNearby == nil {
			return userErr("nearby mode is not available on this system")
		}
		t := n.cfg.NewNearby()
		if err := t.Listen(n.acceptNearby); err != nil {
			slog.Debug("nearby listen failed", "err", err)
			return userErr("Bluetooth is not available (is the adapter on?)")
		}
		n.near = t
		slog.Info("nearby mode on: listening (a Bluetooth adapter stays non-discoverable)")
	case !on && n.near != nil:
		_ = n.near.Close()
		n.near = nil
		slog.Info("nearby mode off")
	}
	return n.store.SetNearby(ctx, on)
}

// acceptNearby runs the responder side of the profile and serves the stream with the usual handlers.
func (n *Node) acceptNearby(raw io.ReadWriteCloser) {
	setDeadline(raw, nearbyHandshake)
	c, err := nearby.Respond(raw, n.id, func(proto string, peer ed25519.PublicKey) bool {
		if subtle.ConstantTimeCompare(peer, n.id.PublicKey()) == 1 {
			return false
		}
		switch proto {
		case string(p2p.ProtoContact):
			return true
		case string(p2p.ProtoChat), string(p2p.ProtoFilex):
			return n.store.IsContact(peer)
		}
		return false
	}, nil)
	if err != nil {
		slog.Debug("nearby handshake failed", "err", err)
		_ = raw.Close()
		return
	}
	s := nearbyStream{Conn: c, raw: raw}
	s.ExtendDeadline()
	var serve func(stream, []byte) error
	switch c.Protocol {
	case string(p2p.ProtoContact):
		serve = n.serveContact
	case string(p2p.ProtoChat):
		serve = n.serveChat
	default:
		serve = n.serveFilex
	}
	if err := serve(s, c.PeerPub); err != nil {
		slog.Debug("nearby stream ended", "proto", c.Protocol, "err", err)
	}
	_ = s.Close()
}

// openNearby dials the first hint the nearby transport handles and runs the initiator side. A contact we already
// know uses IK; a first contact (an invite) uses XX and checks the key against the invite, as Python does.
func (n *Node) openNearby(ctx context.Context, pub []byte, hints []string, proto string) (stream, error) {
	t := n.nearbyT()
	if t == nil {
		return nil, userErr("peer unreachable")
	}
	for _, h := range hints {
		if !t.Handles(h) {
			continue
		}
		dctx, cancel := context.WithTimeout(ctx, nearbyHandshake)
		raw, err := t.Dial(dctx, h)
		cancel()
		if err != nil {
			slog.Debug("nearby dial failed", "err", err)
			continue
		}
		setDeadline(raw, nearbyHandshake)
		var remote ed25519.PublicKey
		if proto != string(p2p.ProtoContact) {
			remote = pub
		}
		c, err := nearby.Initiate(raw, n.id, proto, remote, nil)
		if err != nil || subtle.ConstantTimeCompare(c.PeerPub, pub) != 1 {
			_ = raw.Close()
			continue
		}
		s := nearbyStream{Conn: c, raw: raw}
		s.ExtendDeadline()
		return s, nil
	}
	return nil, userErr("peer unreachable")
}
