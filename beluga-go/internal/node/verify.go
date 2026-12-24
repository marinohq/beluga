package node

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/marinohq/beluga/beluga-go/internal/identity"
	"github.com/marinohq/beluga/beluga-go/internal/p2p"
	"github.com/marinohq/beluga/beluga-go/internal/store"
	"github.com/marinohq/beluga/beluga-go/internal/wire"
)

// Safety returns the safety number to compare with a contact (spec/app-protocol.md §1.2).
func (n *Node) Safety(ref string) (map[string]any, error) {
	c, err := n.find(ref)
	if err != nil {
		return nil, err
	}
	number, err := identity.SafetyNumber(n.id.PublicKey(), c.Pub)
	if err != nil {
		return nil, err
	}
	return map[string]any{"contact": c.Short(), "name": c.Name, "safety_number": number, "verified": c.Verified}, nil
}

// Verify records whether the user compared a contact's safety number.
func (n *Node) Verify(ctx context.Context, ref string, verified bool) (store.Contact, error) {
	c, err := n.find(ref)
	if err != nil {
		return store.Contact{}, err
	}
	return n.store.SetVerified(ctx, c.Pub, verified)
}

// RemoveContact deletes a contact with its conversation and share permission, forgets cached state about it, and
// hangs up any connection to it. Its streams are refused from then on (guard); it can return only with a new invite.
func (n *Node) RemoveContact(ctx context.Context, ref string) (map[string]any, error) {
	c, err := n.find(ref)
	if err != nil {
		return nil, err
	}
	n.removePartialsOf(c.Pub) // before the store forgets where they are
	if err := n.store.Remove(ctx, c.Pub); err != nil {
		return nil, err
	}
	_ = os.RemoveAll(n.sentDir(c)) // the copies go with the conversation
	k := hex.EncodeToString(c.Pub)
	_ = n.share.Allow(k, false) //nolint:errcheck // the contact is gone either way; a stale entry grants nothing
	n.done(c.Pub)
	n.chatBudgets.forget(c.Pub)
	n.mu.Lock()
	delete(n.pairSecrets, k)
	n.mu.Unlock()
	if pid, err := p2p.PeerIDFromPub(c.Pub); err == nil {
		_ = n.host.Network().ClosePeer(pid)
	}
	pub := n.View(c)
	n.events.emit("contact.removed", Event{"contact": pub})
	return map[string]any{"contact": c.Short(), "name": c.Name, "removed": true}, nil
}

// Rename gives a contact a new local name. Nobody else sees it, and it stays when the contact re-redeems an invite.
func (n *Node) Rename(ctx context.Context, ref, name string) (store.Contact, error) {
	name = strings.TrimSpace(name)
	if name == "" || !wire.ValidDisplayName(name) {
		return store.Contact{}, userErr("name: 1 to 64 bytes, no control or direction characters")
	}
	c, err := n.find(ref)
	if err != nil {
		return store.Contact{}, err
	}
	c, err = n.store.Rename(ctx, c.Pub, name)
	if errors.Is(err, store.ErrNameTaken) {
		return store.Contact{}, userErr(fmt.Sprintf("another contact is already called %q", name))
	}
	return c, err
}
