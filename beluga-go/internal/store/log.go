package store

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/wire"
)

// The conversation log (chat 0.3.0, spec §5.5, ADR 0019): the Lamport counter per conversation, the events this
// node's user made that still have to reach the contact, and the contact's events that arrived before the message
// they point at.

// Event is a reaction, edit, delete or read receipt: one this node's user made (kept in the events table until the
// contact acknowledges it) or one from the contact whose target hasn't arrived yet (kept in the orphans table).
type Event struct {
	ID      []byte `json:"id"`
	Contact []byte `json:"contact"`
	Type    uint64 `json:"t"` // wire.TypeReact, TypeEdit, TypeDelete or TypeRead
	Target  []byte `json:"target,omitempty"`
	Emoji   string `json:"emoji,omitempty"`
	Text    string `json:"text,omitempty"`
	Lamport uint64 `json:"lamport"`
}

// Waiting events from a contact: at most this many per conversation, for at most this long (spec §5.5).
const (
	MaxOrphans = 256
	OrphanTTL  = 7 * 24 * time.Hour
)

// Outcome says what Apply did with an event.
type Outcome int

// The outcomes of Apply.
const (
	Applied Outcome = iota // the message changed
	Stale                  // a newer edit or reaction is already there, or the message is deleted: nothing changed
	Refused                // not allowed (someone else's message, a sticker to edit…): dropped
	Orphan                 // the target isn't here yet: kept aside (contact's events only)
)

// ErrRefused: the user tried to change a message they may not change.
var ErrRefused = errors.New("store: not allowed for that message")

func (s *Store) contactLocked(pub []byte) (*Contact, error) {
	c, ok := s.contacts[hex.EncodeToString(pub)]
	if !ok {
		return nil, ErrNotContact
	}
	return c, nil
}

// Tick advances a conversation's counter for something this node sends and returns the new value. It stops at
// wire.MaxLamport.
func (s *Store) Tick(ctx context.Context, contact []byte) (uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.contactLocked(contact)
	if err != nil {
		return 0, err
	}
	next := *c
	next.Lamport = min(c.Lamport+1, wire.MaxLamport)
	if err := s.saveContactLocked(ctx, &next); err != nil {
		return 0, err
	}
	*c = next
	return c.Lamport, nil
}

// Observe raises a conversation's counter to a received value.
func (s *Store) Observe(ctx context.Context, contact []byte, l uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.contactLocked(contact)
	if err != nil {
		return err
	}
	if l <= c.Lamport {
		return nil
	}
	next := *c
	next.Lamport = min(l, wire.MaxLamport)
	if err := s.saveContactLocked(ctx, &next); err != nil {
		return err
	}
	*c = next
	return nil
}

// SetReadL records how far the contact read (a READ), keeping the highest, and reports whether it changed.
func (s *Store) SetReadL(ctx context.Context, contact []byte, l uint64) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.contactLocked(contact)
	if err != nil || l <= c.ReadL {
		return false, err
	}
	next := *c
	next.ReadL = l
	if err := s.saveContactLocked(ctx, &next); err != nil {
		return false, err
	}
	*c = next
	return true, nil
}

// SetReceipts records whether the user wants read receipts.
func (s *Store) SetReceipts(ctx context.Context, on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.settings
	next.Receipts = on
	if err := s.saveKVLocked(ctx, "settings", next); err != nil {
		return err
	}
	s.settings = next
	return nil
}

// AddEvent keeps an event for the outbox. A newer read receipt replaces any older one still waiting: only the
// furthest point matters.
func (s *Store) AddEvent(ctx context.Context, e Event) error {
	conv, eid := s.k.lookup("conv", e.Contact), s.k.lookup("event", e.ID)
	sealed, err := s.sealJSONWith(ad("events", append(append([]byte{}, conv...), eid...)), e)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.contactLocked(e.Contact); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if e.Type == wire.TypeRead {
		if _, err := tx.ExecContext(ctx, `DELETE FROM events WHERE conv = ? AND kind = ?`, conv, wire.TypeRead); err != nil {
			return fmt.Errorf("store: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO events (conv, eid, kind, sealed) VALUES (?, ?, ?, ?)`,
		conv, eid, e.Type, sealed); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	return nil
}

// PendingEvents returns the events waiting for their contact, oldest first. With contact nil, everyone's.
func (s *Store) PendingEvents(ctx context.Context, contact []byte) ([]Event, error) {
	q, args := `SELECT conv, eid, sealed FROM events ORDER BY seq`, []any{}
	if contact != nil {
		q, args = `SELECT conv, eid, sealed FROM events WHERE conv = ? ORDER BY seq`, []any{s.k.lookup("conv", contact)}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Event
	for rows.Next() {
		var conv, eid, sealed []byte
		if err := rows.Scan(&conv, &eid, &sealed); err != nil {
			return nil, fmt.Errorf("store: %w", err)
		}
		var e Event
		if err := s.openJSONWith(ad("events", append(append([]byte{}, conv...), eid...)), sealed, &e); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	return out, nil
}

// EventDone forgets an event the contact acknowledged (or that can't be sent to it).
func (s *Store) EventDone(ctx context.Context, contact, id []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.db.ExecContext(ctx, `DELETE FROM events WHERE conv = ? AND eid = ?`,
		s.k.lookup("conv", contact), s.k.lookup("event", id)); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	return nil
}

// Apply applies a reaction, edit or delete to its target and returns the message as it is now. fromContact says
// who made the event: the contact (received) or this node's user. The rules are spec §5.5's: an edit or delete
// only to the maker's own messages, an edit only to a text, the higher Lamport value wins, and a deleted message
// stays deleted. A contact's event whose target isn't here yet is kept aside (Orphan); the user's gets
// ErrNoMessage, and ErrRefused when it isn't allowed.
func (s *Store) Apply(ctx context.Context, e Event, fromContact bool) (Message, Outcome, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.contactLocked(e.Contact); err != nil {
		return Message{}, Refused, err
	}
	out := Applied
	m, err := s.updateLocked(ctx, e.Contact, e.Target, func(m *Message) bool {
		out = applyTo(m, e, fromContact)
		return out == Applied
	})
	switch {
	case errors.Is(err, ErrNoMessage) && fromContact:
		return Message{}, Orphan, s.keepOrphanLocked(ctx, e)
	case err != nil:
		return Message{}, Refused, err
	case out == Refused && !fromContact:
		return m, out, ErrRefused
	}
	return m, out, nil
}

// applyTo changes m by e and says what it did.
func applyTo(m *Message, e Event, fromContact bool) Outcome {
	own := m.Outgoing != fromContact // the event's maker sent m
	switch e.Type {
	case wire.TypeReact:
		r := &m.Mine
		if fromContact {
			r = &m.Theirs
		}
		if m.Deleted {
			return Stale
		}
		if *r != nil && (*r).L >= e.Lamport {
			return Stale
		}
		*r = &Reaction{Emoji: e.Emoji, L: e.Lamport}
	case wire.TypeEdit:
		if !own || m.Sticker != nil || m.File != nil {
			return Refused
		}
		if m.Deleted || m.EditL >= e.Lamport {
			return Stale
		}
		m.Text, m.Edited, m.EditL = e.Text, true, e.Lamport
	case wire.TypeDelete:
		if !own || (m.File != nil && m.State == StateSending) {
			return Refused
		}
		if m.Deleted {
			return Stale
		}
		// Only the mark stays: no text, no sticker, no file name, no reactions.
		*m = Message{ID: m.ID, Contact: m.Contact, Outgoing: m.Outgoing, SentAtMS: m.SentAtMS, State: m.State,
			Lamport: m.Lamport, Deleted: true}
	default:
		return Refused
	}
	return Applied
}

// keepOrphanLocked keeps a contact's event until its target arrives, dropping the oldest beyond MaxOrphans and any
// older than OrphanTTL. s.mu must be held.
func (s *Store) keepOrphanLocked(ctx context.Context, e Event) error {
	conv, target := s.k.lookup("conv", e.Contact), s.k.lookup("msg", e.Target)
	sealed, err := s.sealJSONWith(ad("orphans", append(append([]byte{}, conv...), target...)), e)
	if err != nil {
		return err
	}
	now := time.Now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM orphans WHERE at < ?`, now.Add(-OrphanTTL).Unix()); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM orphans WHERE conv = ? AND seq NOT IN
		(SELECT seq FROM orphans WHERE conv = ? ORDER BY seq DESC LIMIT ?)`, conv, conv, MaxOrphans-1); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO orphans (conv, target, at, sealed) VALUES (?, ?, ?, ?)`,
		conv, target, now.Unix(), sealed); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	return nil
}

// TakeOrphans returns, oldest first, and forgets the contact's waiting events that point at target.
func (s *Store) TakeOrphans(ctx context.Context, contact, target []byte) ([]Event, error) {
	conv, tk := s.k.lookup("conv", contact), s.k.lookup("msg", target)
	rowAD := ad("orphans", append(append([]byte{}, conv...), tk...))
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.db.QueryContext(ctx, `SELECT sealed FROM orphans WHERE conv = ? AND target = ? AND at >= ? ORDER BY seq`,
		conv, tk, time.Now().Add(-OrphanTTL).Unix())
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	var out []Event
	for rows.Next() {
		var sealed []byte
		if err := rows.Scan(&sealed); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("store: %w", err)
		}
		var e Event
		if err := s.openJSONWith(rowAD, sealed, &e); err != nil {
			_ = rows.Close()
			return nil, err
		}
		out = append(out, e)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	if len(out) > 0 {
		if _, err := s.db.ExecContext(ctx, `DELETE FROM orphans WHERE conv = ? AND target = ?`, conv, tk); err != nil {
			return nil, fmt.Errorf("store: %w", err)
		}
	}
	return out, nil
}
