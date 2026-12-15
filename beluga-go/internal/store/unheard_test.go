package store

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// noon is near the real time: Open drops files older than UnheardFor by the real clock, so a fixed date would expire.
var noon = time.Now().UTC().Truncate(time.Hour)

func offer(i int) Offered {
	return Offered{Name: "notes.txt", Size: 5, BLAKE3: bytes.Repeat([]byte{byte(i)}, 32)} //nolint:gosec // small
}

func receive(t *testing.T, s *Store, pub []byte, i int, at time.Time) ReceivedFile {
	t.Helper()
	f, err := s.AddReceivedFile(context.Background(), Message{
		ID: mid(i), Contact: pub, State: StateReceived, File: &File{Name: "notes.txt", Size: 5, Path: "/secret/place/notes.txt"},
	}, offer(i), at)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func remembered(t *testing.T, s *Store, pub []byte, o Offered, at time.Time) bool {
	t.Helper()
	f, ok, err := s.Unheard(context.Background(), pub, o, at)
	if err != nil || (ok && f.Path != "/secret/place/notes.txt") {
		t.Fatalf("%+v %v", f, err)
	}
	return ok
}

func TestReceivedFileIsRememberedUntilHeard(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, dir, key, pub := conv(t)
	unread(t, s, pub, 0)
	f := receive(t, s, pub, 1, noon)
	unread(t, s, pub, 1)
	other, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Put(ctx, Contact{Pub: other, Name: "eve"}); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	for _, name := range []string{DBFile, DBFile + "-wal"} { // sealed like the rest
		b, err := os.ReadFile(filepath.Join(dir, name)) //nolint:gosec // test temp file
		if err == nil && (bytes.Contains(b, []byte("notes.txt")) || bytes.Contains(b, offer(1).BLAKE3)) {
			t.Fatalf("%s shows the file", name)
		}
	}
	if s, err = Open(ctx, dir, key); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if h, err := s.History(ctx, pub, 10); err != nil || len(h) != 1 || h[0].File == nil {
		t.Fatalf("%v %v", h, err)
	}
	name, size := offer(1), offer(1)
	name.Name, size.Size = "other.txt", 6
	for what, o := range map[string]Offered{"hash": offer(2), "name": name, "size": size} {
		if remembered(t, s, pub, o, noon) {
			t.Errorf("another %s matches", what)
		}
	}
	if remembered(t, s, other, offer(1), noon) {
		t.Error("another contact's")
	}
	if !remembered(t, s, pub, offer(1), noon.Add(UnheardFor)) || remembered(t, s, pub, offer(1), noon.Add(UnheardFor+time.Second)) {
		t.Error("not 7 days")
	}
	if err := s.Heard(ctx, f); err != nil || remembered(t, s, pub, offer(1), noon) {
		t.Errorf("%v", err)
	}
	// The same file came twice: the end of the first says nothing about the second.
	first := receive(t, s, pub, 2, noon)
	if _, err := s.AddReceivedFile(ctx, Message{ID: mid(3), Contact: pub, State: StateReceived, File: &File{Path: "/secret/place/notes.txt"}}, offer(2), noon); err != nil {
		t.Fatal(err)
	}
	if err := s.Heard(ctx, first); err != nil || !remembered(t, s, pub, offer(2), noon) {
		t.Errorf("%v", err)
	}
}

func rowsOf(t *testing.T, s *Store) (n int) {
	t.Helper()
	if err := s.db.QueryRowContext(context.Background(), `SELECT count(*) FROM unheard`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestReceivedFilesAreBounded(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, dir, key, pub := conv(t)
	now := time.Now()
	for i := range maxUnheard + 10 {
		receive(t, s, pub, i, now)
	}
	if rowsOf(t, s) != maxUnheard || remembered(t, s, pub, offer(9), now) || !remembered(t, s, pub, offer(10), now) {
		t.Fatalf("%d rows", rowsOf(t, s))
	}
	if err := s.Remove(ctx, pub); err != nil || rowsOf(t, s) != 0 {
		t.Fatalf("%v, %d rows of a removed contact", err, rowsOf(t, s))
	}
	if _, err := s.AddReceivedFile(ctx, Message{ID: mid(1), Contact: pub, File: &File{}}, offer(1), now); !errors.Is(err, ErrNotContact) {
		t.Fatalf("%v", err)
	}
	if err := s.Put(ctx, Contact{Pub: pub, Name: "bob"}); err != nil {
		t.Fatal(err)
	}
	receive(t, s, pub, 200, now.Add(-UnheardFor-time.Hour))
	receive(t, s, pub, 201, now)
	_ = s.Close()
	var err error
	if s, err = Open(ctx, dir, key); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if rowsOf(t, s) != 1 || !remembered(t, s, pub, offer(201), now) {
		t.Fatalf("%d rows after a restart", rowsOf(t, s))
	}
}

// The item and the memory of its file are stored together or not at all.
func TestReceivedFileIsAllOrNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _, _, pub := conv(t)
	if _, err := s.db.ExecContext(ctx, `DROP TABLE unheard`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddReceivedFile(ctx, Message{ID: mid(1), Contact: pub, State: StateReceived, File: &File{}}, offer(1), noon); err == nil {
		t.Fatal("stored half")
	}
	if h, err := s.History(ctx, pub, 10); err != nil || len(h) != 0 {
		t.Fatalf("%v %v", h, err)
	}
}

// A store from before has no such table.
func TestReceivedFilesInAnOlderStore(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, dir, key, pub := conv(t)
	add(t, s, pub, 1, false, "kept")
	if _, err := s.db.ExecContext(ctx, `DROP TABLE unheard`); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	s, err := Open(ctx, dir, key)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	receive(t, s, pub, 2, noon)
	if h, err := s.History(ctx, pub, 10); err != nil || len(h) != 2 || !remembered(t, s, pub, offer(2), noon) {
		t.Fatalf("%v %v", h, err)
	}
}
