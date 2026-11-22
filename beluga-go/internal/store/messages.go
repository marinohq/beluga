package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Message states (spec/local-api.md). Outgoing messages are pending until the contact ACKs them, then delivered.
const (
	StatePending   = "pending"
	StateDelivered = "delivered"
	StateReceived  = "received" // incoming
)

// Message is one chat message in a conversation.
type Message struct {
	ID       []byte `json:"id"`
	Contact  []byte `json:"contact"` // the contact's public key
	Outgoing bool   `json:"out"`
	Text     string `json:"text"`
	SentAtMS uint64 `json:"at"`
	State    string `json:"state"`
}

func (s *Store) msgKeys(contact, id []byte) (conv, mid, rowAD []byte) {
	conv = s.k.lookup("conv", contact)
	mid = s.k.lookup("msg", id)
	return conv, mid, ad("messages", append(append([]byte{}, conv...), mid...))
}

// AddMessage stores m and reports whether it was new. A message whose ID is already in the conversation is not
// stored again (a retry whose ACK was lost, spec §5.2), and AddMessage returns false.
func (s *Store) AddMessage(ctx context.Context, m Message) (bool, error) {
	conv, mid, rowAD := s.msgKeys(m.Contact, m.ID)
	sealed, err := s.sealJSONAD(m, rowAD)
	if err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO messages (conv, mid, pending, sealed) VALUES (?, ?, ?, ?)`,
		conv, mid, m.State == StatePending, sealed)
	if err != nil {
		return false, fmt.Errorf("store: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: %w", err)
	}
	return n == 1, nil
}

// SetState changes a stored message's state.
func (s *Store) SetState(ctx context.Context, contact, id []byte, state string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	conv, mid, rowAD := s.msgKeys(contact, id)
	var sealed []byte
	err := s.db.QueryRowContext(ctx, `SELECT sealed FROM messages WHERE conv = ? AND mid = ?`, conv, mid).Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("store: no such message")
	}
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}
	m, err := s.openMessage(sealed, rowAD)
	if err != nil {
		return err
	}
	m.State = state
	if sealed, err = s.sealJSONAD(m, rowAD); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE messages SET pending = ?, sealed = ? WHERE conv = ? AND mid = ?`,
		state == StatePending, sealed, conv, mid); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	return nil
}

// History returns the last limit messages with a contact, oldest first.
func (s *Store) History(ctx context.Context, contact []byte, limit int) ([]Message, error) {
	conv := s.k.lookup("conv", contact)
	return s.query(ctx, `SELECT conv, mid, sealed FROM (SELECT seq, conv, mid, sealed FROM messages WHERE conv = ?
		ORDER BY seq DESC LIMIT ?) ORDER BY seq`, conv, limit)
}

// Pending returns the outgoing messages that still wait for their contact, oldest first. With contact set, only
// that contact's.
func (s *Store) Pending(ctx context.Context, contact []byte) ([]Message, error) {
	if contact == nil {
		return s.query(ctx, `SELECT conv, mid, sealed FROM messages WHERE pending = 1 ORDER BY seq`)
	}
	return s.query(ctx, `SELECT conv, mid, sealed FROM messages WHERE pending = 1 AND conv = ? ORDER BY seq`,
		s.k.lookup("conv", contact))
}

func (s *Store) query(ctx context.Context, q string, args ...any) ([]Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Message{}
	for rows.Next() {
		var conv, mid, sealed []byte
		if err := rows.Scan(&conv, &mid, &sealed); err != nil {
			return nil, fmt.Errorf("store: %w", err)
		}
		m, err := s.openMessage(sealed, ad("messages", append(append([]byte{}, conv...), mid...)))
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	return out, nil
}

func (s *Store) sealJSONAD(m Message, rowAD []byte) ([]byte, error) {
	return s.sealJSONWith(rowAD, m)
}

func (s *Store) openMessage(sealed, rowAD []byte) (Message, error) {
	var m Message
	plain, err := s.k.open(sealed, rowAD)
	if err != nil {
		return m, err
	}
	if err := jsonUnmarshal(plain, &m); err != nil {
		return m, fmt.Errorf("store: message row: %w", err)
	}
	return m, nil
}
