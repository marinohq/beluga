package node

import (
	"bytes"
	"context"
	"encoding/hex"
	"io"
	"log/slog"
	"os"
	"time"

	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"

	"github.com/marinohq/beluga/beluga-go/internal/p2p"
	"github.com/marinohq/beluga/beluga-go/internal/profile"
	"github.com/marinohq/beluga/beluga-go/internal/store"
	"github.com/marinohq/beluga/beluga-go/internal/wire"
)

// serveProfile takes a contact's PROFILE (spec §5.5): a newer version updates its portrait or picture, and its name
// while that is the one it suggested. A picture the store doesn't have yet is fetched on the same stream.
func (n *Node) serveProfile(s stream, pub []byte) error {
	c, ok := n.store.Get(pub)
	if !ok {
		return store.ErrNotFound
	}
	p, data, err := profile.Receive(s, func(p *wire.Profile) bool {
		if p.Version <= c.ProfileVersion {
			return false
		}
		_, have := n.store.Picture(n.life, hex.EncodeToString(p.Picture))
		return !have
	})
	if err != nil {
		return err
	}
	if len(p.Picture) > 0 && data == nil {
		if _, have := n.store.Picture(n.life, hex.EncodeToString(p.Picture)); !have && p.Version > c.ProfileVersion {
			return nil // not fetched: keep the old profile until the picture comes with it
		}
	}
	updated, changed, err := n.store.SetContactProfile(n.life, pub, store.Profile{
		Name: p.Name, Portrait: p.Portrait, Picture: p.Picture, Version: p.Version,
	}, data)
	if err != nil {
		return err
	}
	if changed {
		n.events.emit("contact.updated", Event{"contact": n.View(updated)})
	}
	return nil
}

// tellProfile sends this node's profile to a connected contact, once per version and connection.
func (n *Node) tellProfile(ctx context.Context, pid peer.ID) {
	p := n.store.Profile()
	n.mu.Lock()
	if n.toldProfile[pid] == p.Version {
		n.mu.Unlock()
		return
	}
	n.toldProfile[pid] = p.Version
	n.mu.Unlock()
	ctx, cancel := context.WithTimeout(network.WithNoDial(ctx, "profile"), streamTimeout)
	defer cancel()
	s, err := n.host.NewStream(ctx, pid, p2p.ProtoProfile)
	if err != nil {
		n.forgetToldProfile(pid, p.Version) // gone, or an older Beluga: try again on the next connection
		return
	}
	defer func() { _ = s.Close() }()
	_ = s.SetDeadline(time.Now().Add(streamTimeout))
	picture := []byte{}
	if len(p.Picture) > 0 {
		picture = p.Picture
	}
	msg := &wire.Profile{Version: p.Version, Name: p.Name, Portrait: p.Portrait, Picture: picture}
	err = profile.Send(s, msg, func() []byte {
		data, _ := n.store.Picture(ctx, hex.EncodeToString(p.Picture))
		return data
	})
	if err != nil {
		n.forgetToldProfile(pid, p.Version)
		slog.Debug("profile not sent", "peer", pid.ShortString())
	}
}

func (n *Node) forgetToldProfile(pid peer.ID, version uint64) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.toldProfile[pid] == version {
		delete(n.toldProfile, pid)
	}
}

// tellProfileAll sends a changed profile to every contact connected now; the others get it when they connect.
func (n *Node) tellProfileAll() {
	for _, c := range n.store.Contacts() {
		if pid, err := p2p.PeerIDFromPub(c.Pub); err == nil && n.host.Network().Connectedness(pid) == network.Connected {
			go n.tellProfile(n.life, pid)
		}
	}
}

// SetPortrait makes a drawn Balu ("wave-3") this node's profile picture; "" removes the picture.
func (n *Node) SetPortrait(portrait string) error {
	if !wire.ValidPortrait(portrait) {
		return userErr("portrait: expected <pose>-<digit>")
	}
	return n.setPicture(portrait, nil)
}

// SetPictureFile makes a picture from the user's image file (JPEG, PNG or GIF) and sets it as the profile picture.
func (n *Node) SetPictureFile(path string) error {
	f, err := os.Open(path) //nolint:gosec // the user picked this file in their own app
	if err != nil {
		return userErr("picture: can't open the file")
	}
	defer func() { _ = f.Close() }()
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(io.LimitReader(f, profile.MaxSourceBytes+1)); err != nil {
		return userErr("picture: can't read the file")
	}
	data, err := profile.Make(buf.Bytes())
	if err != nil {
		return userErr("picture: use a JPEG, PNG or GIF photo of at most 50 MB")
	}
	return n.setPicture("", data)
}

func (n *Node) setPicture(portrait string, data []byte) error {
	changed, err := n.store.SetPicture(n.life, portrait, data)
	if err != nil {
		return err
	}
	if changed {
		n.tellProfileAll()
	}
	return nil
}

// Picture returns a profile picture by its hex hash: this node's or a contact's.
func (n *Node) Picture(hash string) ([]byte, error) {
	data, ok := n.store.Picture(n.life, hash)
	if !ok {
		return nil, userErr("no such picture")
	}
	return data, nil
}
