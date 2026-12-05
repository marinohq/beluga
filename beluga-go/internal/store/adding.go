package store

import (
	"context"
	"slices"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/discovery/invite"
)

// MaxAdding bounds the invites a node keeps redeeming at once, so a client can't make it dial without end.
const MaxAdding = 32

// Adding is an invite of someone else's that this node could not redeem yet: their node was out of reach. The node
// keeps trying until the invite expires (spec/local-api.md, contact.add). The URI holds the invite's secret, so the row
// is sealed like every other.
type Adding struct {
	URI     string `json:"uri"`
	Name    string `json:"name,omitempty"` // the name the user gave, "" for the inviter's own
	SinceMS int64  `json:"since_ms"`
}

// Invite parses a.URI (checked when it was stored).
func (a Adding) Invite() (*invite.Invite, error) { return invite.Parse(a.URI) }

// Adding returns the invites still being redeemed, oldest first.
func (s *Store) Adding() []Adding {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.adding)
}

// PutAdding keeps an invite to redeem later. One per inviter: a newer invite from the same person replaces the older.
// At most MaxAdding; the oldest goes first.
func (s *Store) PutAdding(ctx context.Context, a Adding) error {
	inv, err := a.Invite()
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.adding = slices.DeleteFunc(s.adding, func(o Adding) bool { return sameInviter(o, inv.Pub) })
	if a.SinceMS == 0 {
		a.SinceMS = time.Now().UnixMilli()
	}
	s.adding = append(s.adding, a)
	if over := len(s.adding) - MaxAdding; over > 0 {
		s.adding = slices.Delete(s.adding, 0, over)
	}
	return s.saveKVLocked(ctx, "adding", s.adding)
}

// DropAdding forgets the invite from the inviter with this public key; it reports whether there was one.
func (s *Store) DropAdding(ctx context.Context, pub []byte) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := len(s.adding)
	s.adding = slices.DeleteFunc(s.adding, func(o Adding) bool { return sameInviter(o, pub) })
	if len(s.adding) == n {
		return false, nil
	}
	return true, s.saveKVLocked(ctx, "adding", s.adding)
}

func sameInviter(a Adding, pub []byte) bool {
	inv, err := a.Invite()
	return err != nil || string(inv.Pub) == string(pub) // a row that no longer parses goes too
}
