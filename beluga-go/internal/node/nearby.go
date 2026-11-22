package node

import (
	"context"
	"crypto/ed25519"
	"crypto/subtle"
	"io"
	"log/slog"
	"time"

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

// startNearby listens on the nearby transport, if configured (ADR 0006).
func (n *Node) startNearby() error {
	if n.cfg.Nearby == nil {
		return nil
	}
	if err := n.cfg.Nearby.Listen(n.acceptNearby); err != nil {
		return err
	}
	slog.Info("nearby mode on: listening (a Bluetooth adapter stays non-discoverable)")
	return nil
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
	if n.cfg.Nearby == nil {
		return nil, userErr("peer unreachable")
	}
	for _, h := range hints {
		if !n.cfg.Nearby.Handles(h) {
			continue
		}
		dctx, cancel := context.WithTimeout(ctx, nearbyHandshake)
		raw, err := n.cfg.Nearby.Dial(dctx, h)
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
