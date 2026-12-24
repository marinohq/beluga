package store

import (
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

// UnheardFor is how long a received file is remembered whose sender may not know that it arrived.
const UnheardFor = 7 * 24 * time.Hour

// maxUnheard is how many of them are remembered per contact, the newest.
const maxUnheard = 64

// Offered is what a contact says about a file it offers (spec §5.3). The same file offered again matches in all of it.
type Offered struct {
	Name   string
	Size   uint64
	BLAKE3 []byte
}

// ReceivedFile is a received file whose sender may not know that it arrived.
type ReceivedFile struct {
	Path string
	// Unrecorded: the file was on its way to Path when the node ended, and has no item in the conversation yet.
	Unrecorded bool
	row        int64
}

// receivedFile is the sealed part of a row. What identifies the file is in the row's lookup column.
type receivedFile struct {
	Path       string `json:"path"`
	AtMS       int64  `json:"at"`
	Unrecorded bool   `json:"unrecorded,omitempty"`
}

// fileKeys are a row's conversation and file columns, and what seals it there.
func (s *Store) fileKeys(contact []byte, o Offered) (conv, fid, rowAD []byte) {
	conv = s.k.lookup("conv", contact)
	id := binary.BigEndian.AppendUint64(nil, o.Size)
	id = binary.BigEndian.AppendUint32(id, uint32(len(o.BLAKE3))) //nolint:gosec // 32
	id = append(append(id, o.BLAKE3...), o.Name...)
	fid = s.k.lookup("file", id)
	return conv, fid, unheardAD(conv, fid)
}

func unheardAD(conv, fid []byte) []byte {
	return ad("unheard", append(append([]byte{}, conv...), fid...))
}

// ExpectFile remembers that a file o from a contact is about to be saved at path, until AddReceivedFile or Heard: if the
// node ends in between, the file is found when it is offered again.
func (s *Store) ExpectFile(ctx context.Context, contact []byte, o Offered, path string, now time.Time) (ReceivedFile, error) {
	conv, fid, rowAD := s.fileKeys(contact, o)
	f, err := s.sealJSONWith(rowAD, receivedFile{Path: path, AtMS: now.UnixMilli(), Unrecorded: true})
	if err != nil {
		return ReceivedFile{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.contacts[hex.EncodeToString(contact)]; !ok {
		return ReceivedFile{}, ErrNotContact
	}
	res, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO unheard (conv, fid, sealed) VALUES (?, ?, ?)`, conv, fid, f)
	if err != nil {
		return ReceivedFile{}, fmt.Errorf("store: %w", err)
	}
	row, err := res.LastInsertId()
	if err != nil {
		return ReceivedFile{}, fmt.Errorf("store: %w", err)
	}
	return ReceivedFile{Path: path, Unrecorded: true, row: row}, nil
}

// AddReceivedFile stores the file item m of a running conversation, and remembers the file o it came from until Heard, in
// one transaction: whoever tells the sender that the file arrived has both, also after a crash.
func (s *Store) AddReceivedFile(ctx context.Context, m Message, o Offered, now time.Time) (ReceivedFile, error) {
	conv, mid, rowAD := s.msgKeys(m.Contact, m.ID)
	sealed, err := s.sealJSONAD(m, rowAD)
	if err != nil {
		return ReceivedFile{}, err
	}
	_, fid, fileAD := s.fileKeys(m.Contact, o)
	f, err := s.sealJSONWith(fileAD, receivedFile{Path: m.File.Path, AtMS: now.UnixMilli()})
	if err != nil {
		return ReceivedFile{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	k := hex.EncodeToString(m.Contact)
	if _, ok := s.contacts[k]; !ok {
		return ReceivedFile{}, ErrNotContact
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ReceivedFile{}, fmt.Errorf("store: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	added, err := insertMessage(ctx, tx, conv, mid, pendingCol(m.State), sealed)
	if err != nil {
		return ReceivedFile{}, err
	}
	res, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO unheard (conv, fid, sealed) VALUES (?, ?, ?)`, conv, fid, f)
	if err != nil {
		return ReceivedFile{}, fmt.Errorf("store: %w", err)
	}
	row, err := res.LastInsertId()
	if err != nil {
		return ReceivedFile{}, fmt.Errorf("store: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM unheard WHERE conv = ? AND seq <=
		(SELECT seq FROM unheard WHERE conv = ? ORDER BY seq DESC LIMIT 1 OFFSET ?)`, conv, conv, maxUnheard); err != nil {
		return ReceivedFile{}, fmt.Errorf("store: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return ReceivedFile{}, fmt.Errorf("store: %w", err)
	}
	if n, ok := s.unread[k]; ok && added {
		s.unread[k] = min(n+1, maxUnread)
	}
	return ReceivedFile{Path: m.File.Path, row: row}, nil
}

// Unheard finds the received file that contact offers again, if it is remembered.
func (s *Store) Unheard(ctx context.Context, contact []byte, o Offered, now time.Time) (ReceivedFile, bool, error) {
	conv, fid, rowAD := s.fileKeys(contact, o)
	s.mu.Lock()
	defer s.mu.Unlock()
	var row int64
	var sealed []byte
	err := s.db.QueryRowContext(ctx, `SELECT seq, sealed FROM unheard WHERE conv = ? AND fid = ?`, conv, fid).Scan(&row, &sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return ReceivedFile{}, false, nil
	}
	if err != nil {
		return ReceivedFile{}, false, fmt.Errorf("store: %w", err)
	}
	f, err := s.openReceived(sealed, rowAD)
	if err != nil || f.expired(now) {
		return ReceivedFile{}, false, err
	}
	return ReceivedFile{Path: f.Path, Unrecorded: f.Unrecorded, row: row}, true, nil
}

// Heard forgets a received file: its sender knows that it arrived, or it isn't there any more.
func (s *Store) Heard(ctx context.Context, f ReceivedFile) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.db.ExecContext(ctx, `DELETE FROM unheard WHERE seq = ?`, f.row); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	return nil
}

func (f receivedFile) expired(now time.Time) bool {
	return now.Sub(time.UnixMilli(f.AtMS)) > UnheardFor
}

func (s *Store) openReceived(sealed, rowAD []byte) (f receivedFile, err error) {
	plain, err := s.k.open(sealed, rowAD)
	if err != nil {
		return f, err
	}
	return f, jsonUnmarshal(plain, &f)
}

// DropExpired forgets what is too old (there are few, and each is opened for its date).
func (s *Store) DropExpired(ctx context.Context, now time.Time) error {
	old, err := s.expired(ctx, now)
	if err != nil {
		return err
	}
	for _, seq := range old {
		if err := s.Heard(ctx, ReceivedFile{row: seq}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) expired(ctx context.Context, now time.Time) ([]int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.db.QueryContext(ctx, `SELECT seq, conv, fid, sealed FROM unheard`)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	var old []int64
	for rows.Next() {
		var seq int64
		var conv, fid, sealed []byte
		if err := rows.Scan(&seq, &conv, &fid, &sealed); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("store: %w", err)
		}
		if f, err := s.openReceived(sealed, unheardAD(conv, fid)); err != nil || f.expired(now) {
			old = append(old, seq)
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	return old, nil
}
