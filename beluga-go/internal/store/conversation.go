package store

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strings"
)

// maxUnread caps an unread count: nobody needs the exact number beyond it.
const maxUnread = 1000

// maxDeletedMarks is how many deleted messages of a conversation are remembered, by the HMAC of their ID and nothing else, so
// that a retry whose ACK was lost doesn't bring one back (spec §5.2: at least the last 4096 IDs).
const maxDeletedMarks = 4096

// Unread returns how many messages from a contact came after the last one that was marked read (at most maxUnread).
func (s *Store) Unread(ctx context.Context, pub []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.unreadLocked(ctx, pub)
}

func (s *Store) unreadLocked(ctx context.Context, pub []byte) (int, error) {
	k := hex.EncodeToString(pub)
	c, ok := s.contacts[k]
	if !ok {
		return 0, nil
	}
	if n, ok := s.unread[k]; ok {
		return n, nil
	}
	after := int64(0)
	if c.ReadSeq != nil {
		after = *c.ReadSeq
	}
	n, err := s.countIncoming(ctx, pub, after)
	if err != nil {
		return 0, err
	}
	s.unread[k] = n
	return n, nil
}

func (s *Store) countIncoming(ctx context.Context, pub []byte, after int64) (int, error) {
	conv := s.k.lookup("conv", pub)
	rows, err := s.db.QueryContext(ctx, `SELECT mid, sealed FROM messages WHERE conv = ? AND seq > ? ORDER BY seq`, conv, after)
	if err != nil {
		return 0, fmt.Errorf("store: %w", err)
	}
	defer func() { _ = rows.Close() }()
	n := 0
	for rows.Next() && n < maxUnread {
		var mid, sealed []byte
		if err := rows.Scan(&mid, &sealed); err != nil {
			return 0, fmt.Errorf("store: %w", err)
		}
		m, err := s.openMessage(sealed, ad("messages", append(append([]byte{}, conv...), mid...)))
		if err != nil {
			return 0, err
		}
		if !m.Outgoing {
			n++
		}
	}
	return n, rows.Err()
}

// MarkRead records that the user saw a conversation up to the message id (nil: all of it), and returns how many are
// unread after that. The mark never moves back.
func (s *Store) MarkRead(ctx context.Context, pub, id []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := hex.EncodeToString(pub)
	c, ok := s.contacts[k]
	if !ok {
		return 0, ErrNotContact
	}
	seq, err := s.seqLocked(ctx, pub, id)
	if err != nil {
		return 0, err
	}
	if c.ReadSeq == nil || seq > *c.ReadSeq {
		c.ReadSeq = &seq
		if err := s.saveContactLocked(ctx, c); err != nil {
			return 0, err
		}
		delete(s.unread, k)
	}
	return s.unreadLocked(ctx, pub)
}

// seqLocked is a message's place in the store, or the last one of the conversation for a nil id (0 if it is empty).
func (s *Store) seqLocked(ctx context.Context, pub, id []byte) (int64, error) {
	conv := s.k.lookup("conv", pub)
	var seq sql.NullInt64
	var err error
	if id == nil {
		err = s.db.QueryRowContext(ctx, `SELECT max(seq) FROM messages WHERE conv = ?`, conv).Scan(&seq)
	} else {
		err = s.db.QueryRowContext(ctx, `SELECT seq FROM messages WHERE conv = ? AND mid = ?`, conv, s.k.lookup("msg", id)).Scan(&seq)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNoMessage
	}
	if err != nil {
		return 0, fmt.Errorf("store: %w", err)
	}
	return seq.Int64, nil
}

// markUpgraded gives contacts from before unread counts a read mark: everything stored so far counts as read.
func (s *Store) markUpgraded(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.contacts {
		if c.ReadSeq != nil {
			continue
		}
		seq, err := s.seqLocked(ctx, c.Pub, nil)
		if err != nil {
			return err
		}
		c.ReadSeq = &seq
		if err := s.saveContactLocked(ctx, c); err != nil {
			return err
		}
	}
	return nil
}

// DeleteMessage removes a message from this store: on this device only. SQLite overwrites the row (secure_delete).
func (s *Store) DeleteMessage(ctx context.Context, pub, id []byte) error {
	conv, mid, _ := s.msgKeys(pub, id)
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `DELETE FROM messages WHERE conv = ? AND mid = ?`, conv, mid)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(ErrNoMessage, err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO deleted (conv, mid) VALUES (?, ?)`, conv, mid); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM deleted WHERE conv = ? AND seq <=
		(SELECT seq FROM deleted WHERE conv = ? ORDER BY seq DESC LIMIT 1 OFFSET ?)`, conv, conv, s.maxDeleted); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	delete(s.unread, hex.EncodeToString(pub))
	return nil
}

func (s *Store) isDeletedLocked(ctx context.Context, conv, mid []byte) (bool, error) {
	var one int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM deleted WHERE conv = ? AND mid = ?`, conv, mid).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("store: %w", err)
	}
	return true, nil
}

// searchBatch is how many rows a search opens before it lets others use the store.
const searchBatch = 500

// Search returns the messages, newest first, whose text or file name contains query (letter case ignored), in one
// conversation or (contact nil) in all: at most limit, and only as many as fits accepts (nil accepts all). more reports
// that there are others. Rows are sealed, so it opens them one by one; nothing in plain text is written.
func (s *Store) Search(
	ctx context.Context, contact []byte, query string, limit int, fits func(Message) bool,
) (found []Message, more bool, err error) {
	query = strings.ToLower(query)
	found = []Message{}
	for before := int64(math.MaxInt64); ; {
		batch, last, err := s.searchBatch(ctx, contact, before)
		if err != nil {
			return nil, false, err
		}
		for _, m := range batch {
			if !strings.Contains(strings.ToLower(m.Text), query) && (m.File == nil || !strings.Contains(strings.ToLower(m.File.Name), query)) {
				continue
			}
			if len(found) == limit || (fits != nil && !fits(m) && len(found) > 0) {
				return found, true, nil
			}
			found = append(found, m)
		}
		if len(batch) < searchBatch {
			return found, false, nil
		}
		before = last
	}
}

func (s *Store) searchBatch(ctx context.Context, contact []byte, before int64) (batch []Message, last int64, err error) {
	q, args := `SELECT seq, conv, mid, sealed FROM messages WHERE seq < ?`, []any{before}
	if contact != nil {
		q, args = q+` AND conv = ?`, append(args, s.k.lookup("conv", contact))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.db.QueryContext(ctx, q+` ORDER BY seq DESC LIMIT ?`, append(args, searchBatch)...)
	if err != nil {
		return nil, 0, fmt.Errorf("store: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var conv, mid, sealed []byte
		if err := rows.Scan(&last, &conv, &mid, &sealed); err != nil {
			return nil, 0, fmt.Errorf("store: %w", err)
		}
		m, err := s.openMessage(sealed, ad("messages", append(append([]byte{}, conv...), mid...)))
		if err != nil {
			return nil, 0, err
		}
		batch = append(batch, m)
	}
	return batch, last, rows.Err()
}
