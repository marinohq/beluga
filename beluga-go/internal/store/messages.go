package store

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"slices"
)

// Message states (spec/local-api.md). Outgoing messages are pending until the contact ACKs them, then delivered.
const (
	StatePending   = "pending"
	StateDelivered = "delivered"
	StateReceived  = "received" // incoming
	// File items (an attachment recorded in the conversation): outgoing ones are sending while the transfer runs,
	// then delivered; waiting when the contact couldn't be reached or the transfer broke (the outbox sends them
	// again when the contact shows up); failed when retrying can't help (declined, file gone, too many attempts).
	StateSending = "sending"
	StateWaiting = "waiting"
	StateFailed  = "failed"
)

// The messages.pending column: 1 for messages the outbox retries, 2 for files being sent (waiting again at the next
// start, since a transfer doesn't outlive the node), 3 for files waiting for their contact, 0 for everything else.
func pendingCol(state string) int {
	switch state {
	case StatePending:
		return 1
	case StateSending:
		return 2
	case StateWaiting:
		return 3
	}
	return 0
}

// File is the attachment a file item stands for. Path is local: where the file is on this machine (the sender's
// original, or where it was saved), and it never leaves the node.
type File struct {
	Name     string `json:"name"`
	Size     uint64 `json:"size"`
	Path     string `json:"path,omitempty"`
	Transfer string `json:"transfer,omitempty"`
	// Attempts counts transfers that started and broke; the outbox gives up after a few.
	Attempts int `json:"attempts,omitempty"`
	// Kind is what the file is meant as (spec §5.7): "" or "file", "image", "voice", "video". For a received file it
	// is the sender's hint. DurationMS is a voice message's or video's length, 0 if none or not known.
	Kind       string `json:"kind,omitempty"`
	DurationMS uint64 `json:"duration_ms,omitempty"`
}

// Message is one chat message in a conversation.
type Message struct {
	ID       []byte `json:"id"`
	Contact  []byte `json:"contact"` // the contact's public key
	Outgoing bool   `json:"out"`
	Text     string `json:"text"`
	SentAtMS uint64 `json:"at"`
	State    string `json:"state"`
	File     *File  `json:"file,omitempty"` // set for file items, whose Text is ""
	// The conversation log (chat 0.3.0, spec §5.6). Rows sealed before it existed have none of these.
	ReplyTo []byte    `json:"reply,omitempty"`   // the message this one answers
	Lamport uint64    `json:"lamport,omitempty"` // 0 for messages from 0.2.0 nodes
	Sticker *Sticker  `json:"sticker,omitempty"` // set for stickers, whose Text is ""
	Edited  bool      `json:"edited,omitempty"`
	EditL   uint64    `json:"edit_l,omitempty"` // the Lamport value of the edit shown
	Deleted bool      `json:"deleted,omitempty"`
	Mine    *Reaction `json:"mine,omitempty"`   // this node's user's reaction
	Theirs  *Reaction `json:"theirs,omitempty"` // the contact's
}

// Sticker is one sticker of a pack; pack 0 is the built-in one.
type Sticker struct {
	Pack  uint64 `json:"pack"`
	Index uint64 `json:"index"`
}

// Reaction is one person's reaction to a message. An empty Emoji is a removed reaction, kept for its Lamport value.
type Reaction struct {
	Emoji string `json:"e,omitempty"`
	L     uint64 `json:"l"`
}

// MaxSentAtMS is the last time a message is shown with, the end of the year 9999. sent_at_ms is the sender's clock (spec
// §5.2), so it can be anything; a client may not be able to decode or format what is beyond this.
const MaxSentAtMS uint64 = 253402300799999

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
	return insertMessage(ctx, s.db, conv, mid, pendingCol(m.State), sealed)
}

// execer is the database or a transaction on it.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func insertMessage(ctx context.Context, db execer, conv, mid []byte, pending int, sealed []byte) (bool, error) {
	res, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO messages (conv, mid, pending, sealed) VALUES (?, ?, ?, ?)`,
		conv, mid, pending, sealed)
	if err != nil {
		return false, fmt.Errorf("store: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: %w", err)
	}
	return n == 1, nil
}

// ErrNotContact: the message's contact is not (or no longer) in the store.
var ErrNotContact = errors.New("store: not a contact")

// AddContactMessage is AddMessage for a running conversation: a message that was on its way while its contact was
// removed is not stored.
func (s *Store) AddContactMessage(ctx context.Context, m Message) (bool, error) {
	conv, mid, rowAD := s.msgKeys(m.Contact, m.ID)
	sealed, err := s.sealJSONAD(m, rowAD)
	if err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	k := hex.EncodeToString(m.Contact)
	if _, ok := s.contacts[k]; !ok {
		return false, ErrNotContact
	}
	if gone, err := s.isDeletedLocked(ctx, conv, mid); err != nil || gone {
		return false, err
	}
	added, err := insertMessage(ctx, s.db, conv, mid, pendingCol(m.State), sealed)
	if n, ok := s.unread[k]; ok && added && !m.Outgoing {
		s.unread[k] = min(n+1, maxUnread)
	}
	return added, err
}

// SetState changes a stored message's state.
func (s *Store) SetState(ctx context.Context, contact, id []byte, state string) error {
	_, err := s.Update(ctx, contact, id, func(m *Message) { m.State = state })
	return err
}

// Update changes a stored message with fn and returns the new version.
func (s *Store) Update(ctx context.Context, contact, id []byte, fn func(*Message)) (Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.updateLocked(ctx, contact, id, func(m *Message) bool { fn(m); return true })
}

// updateLocked changes a stored message with fn, which reports whether it changed anything (nothing is written
// otherwise), and returns the message. s.mu must be held.
func (s *Store) updateLocked(ctx context.Context, contact, id []byte, fn func(*Message) bool) (Message, error) {
	conv, mid, rowAD := s.msgKeys(contact, id)
	var sealed []byte
	err := s.db.QueryRowContext(ctx, `SELECT sealed FROM messages WHERE conv = ? AND mid = ?`, conv, mid).Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return Message{}, ErrNoMessage
	}
	if err != nil {
		return Message{}, fmt.Errorf("store: %w", err)
	}
	m, err := s.openMessage(sealed, rowAD)
	if err != nil {
		return Message{}, err
	}
	if !fn(&m) {
		return m, nil
	}
	if sealed, err = s.sealJSONAD(m, rowAD); err != nil {
		return Message{}, err
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE messages SET pending = ?, sealed = ? WHERE conv = ? AND mid = ?`,
		pendingCol(m.State), sealed, conv, mid); err != nil {
		return Message{}, fmt.Errorf("store: %w", err)
	}
	return m, nil
}

// ErrNoMessage: no message with that ID in the conversation.
var ErrNoMessage = errors.New("store: no such message")

// GetMessage returns one message of a conversation.
func (s *Store) GetMessage(ctx context.Context, contact, id []byte) (Message, error) {
	conv, mid, _ := s.msgKeys(contact, id)
	ms, err := s.query(ctx, `SELECT conv, mid, sealed FROM messages WHERE conv = ? AND mid = ?`, conv, mid)
	if err != nil {
		return Message{}, err
	}
	if len(ms) == 0 {
		return Message{}, ErrNoMessage
	}
	return ms[0], nil
}

// ResumeSending marks every file still sending as waiting (a node that stopped mid-transfer), so the outbox sends it
// again, and returns how many.
func (s *Store) ResumeSending(ctx context.Context) (int, error) {
	ms, err := s.query(ctx, `SELECT conv, mid, sealed FROM messages WHERE pending = 2`)
	if err != nil {
		return 0, err
	}
	for _, m := range ms {
		if _, err := s.Update(ctx, m.Contact, m.ID, func(m *Message) { m.State = StateWaiting }); err != nil {
			return 0, err
		}
	}
	return len(ms), nil
}

// WaitingFiles returns the outgoing file items waiting for their contact, oldest first. With contact set, only that
// contact's.
func (s *Store) WaitingFiles(ctx context.Context, contact []byte) ([]Message, error) {
	if contact == nil {
		return s.query(ctx, `SELECT conv, mid, sealed FROM messages WHERE pending = 3 ORDER BY seq`)
	}
	return s.query(ctx, `SELECT conv, mid, sealed FROM messages WHERE pending = 3 AND conv = ? ORDER BY seq`,
		s.k.lookup("conv", contact))
}

// History returns the last limit messages with a contact, oldest first.
func (s *Store) History(ctx context.Context, contact []byte, limit int) ([]Message, error) {
	conv := s.k.lookup("conv", contact)
	return s.query(ctx, `SELECT conv, mid, sealed FROM (SELECT seq, conv, mid, sealed FROM messages WHERE conv = ?
		ORDER BY seq DESC LIMIT ?) ORDER BY seq`, conv, limit)
}

// HistoryPage returns the last messages with a contact, oldest first: those older than before (nil for the newest),
// at most limit, and only as many as fits accepts, newest first (nil accepts all; the newest one is always taken).
// more reports whether older ones exist. ErrNoMessage if before isn't in the conversation.
func (s *Store) HistoryPage(
	ctx context.Context, contact, before []byte, limit int, fits func(Message) bool,
) (page []Message, more bool, err error) {
	conv := s.k.lookup("conv", contact)
	s.mu.Lock()
	defer s.mu.Unlock()
	seq := int64(math.MaxInt64)
	if before != nil {
		err := s.db.QueryRowContext(ctx, `SELECT seq FROM messages WHERE conv = ? AND mid = ?`, conv, s.k.lookup("msg", before)).Scan(&seq)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, ErrNoMessage
		}
		if err != nil {
			return nil, false, fmt.Errorf("store: %w", err)
		}
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT mid, sealed FROM messages WHERE conv = ? AND seq < ? ORDER BY seq DESC LIMIT ?`, conv, seq, limit+1)
	if err != nil {
		return nil, false, fmt.Errorf("store: %w", err)
	}
	defer func() { _ = rows.Close() }()
	page = []Message{}
	for rows.Next() {
		var mid, sealed []byte
		if err := rows.Scan(&mid, &sealed); err != nil {
			return nil, false, fmt.Errorf("store: %w", err)
		}
		m, err := s.openMessage(sealed, ad("messages", append(append([]byte{}, conv...), mid...)))
		if err != nil {
			return nil, false, err
		}
		if len(page) == limit || (fits != nil && !fits(m) && len(page) > 0) {
			more = true
			break
		}
		page = append(page, m)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("store: %w", err)
	}
	slices.Reverse(page)
	return page, more, nil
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
	m.SentAtMS = min(m.SentAtMS, MaxSentAtMS) // an earlier version stored what it was sent
	return m, nil
}
