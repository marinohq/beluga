package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// PartialFor is how long the partial file of a broken transfer is kept for a resume (spec §5.7).
const PartialFor = 24 * time.Hour

// Partial is the partial file of a broken incoming transfer: where it is, how many chunks from its start are on disk,
// and the offer it belongs to, which an offer again must match in full to resume.
type Partial struct {
	Path      string `json:"path"`
	Chunks    uint64 `json:"chunks"`
	Size      uint64 `json:"size"`
	ChunkSize uint64 `json:"chunk_size"`
	BLAKE3    []byte `json:"blake3"`
	AtMS      int64  `json:"at"` // when it was last written to
}

func (p Partial) expired(now time.Time) bool { return now.Sub(time.UnixMilli(p.AtMS)) > PartialFor }

func (s *Store) partialKeys(contact, fileID []byte) (conv, fid, rowAD []byte) {
	conv = s.k.lookup("conv", contact)
	fid = s.k.lookup("partial", fileID)
	return conv, fid, ad("partial", append(append([]byte{}, conv...), fid...))
}

// PutPartial records (or updates) the partial file of contact's file fileID.
func (s *Store) PutPartial(ctx context.Context, contact, fileID []byte, p Partial) error {
	conv, fid, rowAD := s.partialKeys(contact, fileID)
	sealed, err := s.sealJSONWith(rowAD, p)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.db.ExecContext(ctx,
		`INSERT OR REPLACE INTO partials (conv, fid, sealed) VALUES (?, ?, ?)`, conv, fid, sealed); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	return nil
}

// GetPartial finds the partial file of contact's file fileID, if one is recorded and not expired.
func (s *Store) GetPartial(ctx context.Context, contact, fileID []byte, now time.Time) (Partial, bool, error) {
	conv, fid, rowAD := s.partialKeys(contact, fileID)
	s.mu.Lock()
	defer s.mu.Unlock()
	var sealed []byte
	err := s.db.QueryRowContext(ctx, `SELECT sealed FROM partials WHERE conv = ? AND fid = ?`, conv, fid).Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return Partial{}, false, nil
	}
	if err != nil {
		return Partial{}, false, fmt.Errorf("store: %w", err)
	}
	var p Partial
	plain, err := s.k.open(sealed, rowAD)
	if err != nil {
		return Partial{}, false, err
	}
	if err := jsonUnmarshal(plain, &p); err != nil {
		return Partial{}, false, err
	}
	return p, !p.expired(now), nil
}

// DropPartial forgets the partial file of contact's file fileID. The caller removes the file.
func (s *Store) DropPartial(ctx context.Context, contact, fileID []byte) error {
	conv, fid, _ := s.partialKeys(contact, fileID)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.db.ExecContext(ctx, `DELETE FROM partials WHERE conv = ? AND fid = ?`, conv, fid); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	return nil
}

// Partials returns the paths of the recorded partial files: those of contact, or all of them for a nil contact. With
// expiredOnly it returns only those older than PartialFor, and forgets them; the caller removes the files.
func (s *Store) Partials(ctx context.Context, contact []byte, now time.Time, expiredOnly bool) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	q, args := `SELECT conv, fid, sealed FROM partials`, []any{}
	if contact != nil {
		q, args = q+` WHERE conv = ?`, append(args, s.k.lookup("conv", contact))
	}
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	type key struct{ conv, fid []byte }
	var paths []string
	var old []key
	for rows.Next() {
		var conv, fid, sealed []byte
		if err := rows.Scan(&conv, &fid, &sealed); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("store: %w", err)
		}
		var p Partial
		plain, err := s.k.open(sealed, ad("partial", append(append([]byte{}, conv...), fid...)))
		if err == nil {
			err = jsonUnmarshal(plain, &p)
		}
		bad := err != nil || p.expired(now)
		if bad {
			old = append(old, key{conv, fid})
		}
		if (bad || !expiredOnly) && p.Path != "" {
			paths = append(paths, p.Path)
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	if expiredOnly {
		for _, k := range old {
			if _, err := s.db.ExecContext(ctx, `DELETE FROM partials WHERE conv = ? AND fid = ?`, k.conv, k.fid); err != nil {
				return nil, fmt.Errorf("store: %w", err)
			}
		}
	}
	return paths, nil
}
