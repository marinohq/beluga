package store

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func conv(t *testing.T) (s *Store, dir string, key, pub []byte) {
	t.Helper()
	dir, key = t.TempDir(), bytes.Repeat([]byte{7}, 32)
	s, err := Open(context.Background(), dir, key)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	pub, _, err = ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Put(context.Background(), Contact{Pub: pub, Name: "bob"}); err != nil {
		t.Fatal(err)
	}
	return s, dir, key, pub
}

func mid(i int) []byte { return fmt.Appendf(nil, "%016d", i) }

func add(t *testing.T, s *Store, pub []byte, i int, out bool, text string) bool {
	t.Helper()
	st := StateReceived
	if out {
		st = StatePending
	}
	ok, err := s.AddContactMessage(context.Background(), Message{ID: mid(i), Contact: pub, Outgoing: out, Text: text, SentAtMS: uint64(i), State: st}) //nolint:gosec // small
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

func unread(t *testing.T, s *Store, pub []byte, want int) {
	t.Helper()
	if n, err := s.Unread(context.Background(), pub); err != nil || n != want {
		t.Helper()
		t.Fatalf("unread %d, want %d (%v)", n, want, err)
	}
}

func TestUnreadCountsAndSurvivesRestart(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, dir, key, pub := conv(t)
	unread(t, s, pub, 0)
	for i := range 5 {
		add(t, s, pub, i, i == 1, "x") // one of them is ours
	}
	unread(t, s, pub, 4)
	if n, err := s.MarkRead(ctx, pub, mid(2)); err != nil || n != 2 {
		t.Fatalf("%d %v", n, err)
	}
	if n, err := s.MarkRead(ctx, pub, mid(0)); err != nil || n != 2 { // never back
		t.Fatalf("%d %v", n, err)
	}
	add(t, s, pub, 5, false, "x")
	add(t, s, pub, 5, false, "x") // a retry is not a new message
	unread(t, s, pub, 3)
	if err := s.Put(ctx, Contact{Pub: pub, Name: "robert"}); err != nil { // a new invite, a rename
		t.Fatal(err)
	}
	_ = s.Close()
	s, err := Open(ctx, dir, key)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	unread(t, s, pub, 3)
	if n, err := s.MarkRead(ctx, pub, nil); err != nil || n != 0 {
		t.Fatalf("%d %v", n, err)
	}
	if _, err := s.MarkRead(ctx, pub, mid(99)); !errors.Is(err, ErrNoMessage) {
		t.Fatalf("%v", err)
	}
	if _, err := s.MarkRead(ctx, []byte("nobody"), nil); !errors.Is(err, ErrNotContact) {
		t.Fatalf("%v", err)
	}
}

// A store from before unread counts: what is in it counts as read.
func TestUnreadAfterUpgrade(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, dir, key, pub := conv(t)
	add(t, s, pub, 1, false, "old")
	s.mu.Lock()
	for _, c := range s.contacts {
		c.ReadSeq = nil
		if err := s.saveContactLocked(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	s.mu.Unlock()
	_ = s.Close()
	s, err := Open(ctx, dir, key)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	unread(t, s, pub, 0)
	add(t, s, pub, 2, false, "new")
	unread(t, s, pub, 1)
}

func TestDeleteMessage(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, dir, key, pub := conv(t)
	const secret = "the words that must not stay behind"
	add(t, s, pub, 1, false, secret)
	add(t, s, pub, 2, true, "ours")
	if err := s.DeleteMessage(ctx, pub, mid(1)); err != nil {
		t.Fatal(err)
	}
	unread(t, s, pub, 0)
	if err := s.DeleteMessage(ctx, pub, mid(1)); !errors.Is(err, ErrNoMessage) {
		t.Fatalf("%v", err)
	}
	if err := s.DeleteMessage(ctx, pub, mid(2)); err != nil { // pending: it never goes
		t.Fatal(err)
	}
	if p, _ := s.Pending(ctx, pub); len(p) != 0 {
		t.Fatal("a deleted message is still pending")
	}
	_ = s.Close()
	s, err := Open(ctx, dir, key)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if ms, _ := s.History(ctx, pub, 10); len(ms) != 0 {
		t.Fatalf("%d messages after a restart", len(ms))
	}
	// Its sender, who never heard our ACK, sends it again: it stays deleted (spec §5.2, one message per ID).
	if add(t, s, pub, 1, false, secret) {
		t.Fatal("a deleted message came back")
	}
	if err := s.Remove(ctx, pub); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := s.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM deleted) + (SELECT count(*) FROM messages)`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("%d rows after removing the contact (%v)", left, err)
	}
}

func TestDeletedMarksAreBounded(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _, _, pub := conv(t)
	const maxDeleted = 30
	s.maxDeleted = maxDeleted
	for i := range maxDeleted + 20 {
		add(t, s, pub, i, false, "x")
		if err := s.DeleteMessage(ctx, pub, mid(i)); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM deleted`).Scan(&n); err != nil || n != maxDeleted {
		t.Fatalf("%d marks (%v)", n, err)
	}
	if add(t, s, pub, maxDeleted+19, false, "x") {
		t.Fatal("the newest mark is gone")
	}
}

// Two contacts can use the same message ID, and one contact's deleted messages say nothing about another's.
func TestDeletedMessagesArePerContact(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _, _, pub := conv(t)
	other, _, _ := ed25519.GenerateKey(rand.Reader)
	if err := s.Put(ctx, Contact{Pub: other, Name: "eve"}); err != nil {
		t.Fatal(err)
	}
	add(t, s, other, 5, false, "eve's first, with the oldest mark of all")
	if err := s.DeleteMessage(ctx, other, mid(5)); err != nil {
		t.Fatal(err)
	}
	add(t, s, pub, 1, false, "bob's")
	add(t, s, other, 1, false, "eve's")
	if err := s.DeleteMessage(ctx, pub, mid(1)); err != nil {
		t.Fatal(err)
	}
	if h, err := s.History(ctx, other, 10); err != nil || len(h) != 1 {
		t.Fatalf("%v %v", h, err)
	}
	if !add(t, s, other, 2, false, "eve's next") {
		t.Fatal("not stored")
	}
	if err := s.DeleteMessage(ctx, other, mid(1)); err != nil { // her message is deleted by its own mark
		t.Fatal(err)
	}
	s.maxDeleted = 5
	if add(t, s, other, 5, false, "x") {
		t.Fatal("eve's first came back")
	}
	del := func(pub []byte, i int) {
		t.Helper()
		if _, err := s.AddContactMessage(ctx, Message{ID: mid(i), Contact: pub, Text: "x", SentAtMS: uint64(i), State: StateReceived}); err != nil { //nolint:gosec // small
			t.Fatal(err)
		}
		if err := s.DeleteMessage(ctx, pub, mid(i)); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 4 { // bob has 5 marks, the first of them older than any of eve's next
		del(pub, 10+i)
	}
	for i := range 3 {
		del(other, 20+i)
	}
	del(pub, 14) // a sixth: his first goes, and nobody else's
	for _, i := range []int{10, 11, 12, 13, 14} {
		if add(t, s, pub, i, false, "x") {
			t.Errorf("bob's %d came back", i)
		}
	}
	for _, i := range []int{5, 1, 20, 21, 22} {
		if add(t, s, other, i, false, "x") {
			t.Errorf("eve's %d came back", i)
		}
	}
	if !add(t, s, pub, 1, false, "x") {
		t.Error("the oldest mark is kept")
	}
}

func TestSearch(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, dir, _, pub := conv(t)
	other, _, _ := ed25519.GenerateKey(rand.Reader)
	if err := s.Put(ctx, Contact{Pub: other, Name: "eve"}); err != nil {
		t.Fatal(err)
	}
	for i := range 1200 { // more than one batch
		add(t, s, pub, i, i%2 == 0, fmt.Sprintf("message %d", i))
	}
	add(t, s, pub, 5000, false, "Grüße aus KÖLN")
	add(t, s, other, 6000, false, "köln again")
	if _, err := s.AddContactMessage(ctx, Message{ID: mid(7000), Contact: pub, State: StateReceived, File: &File{Name: "Koeln-köln.pdf"}}); err != nil {
		t.Fatal(err)
	}
	ids := func(ms []Message) (out []string) {
		for _, m := range ms {
			out = append(out, string(m.ID))
		}
		return out
	}
	for _, c := range []struct {
		contact []byte
		query   string
		limit   int
		want    []int
		more    bool
	}{
		{nil, "köln", 10, []int{7000, 6000, 5000}, false},
		{pub, "KöLn", 10, []int{7000, 5000}, false},
		{nil, "köln", 2, []int{7000, 6000}, true},
		{pub, "message 3", 1, []int{399}, true},
		{pub, "message 1199", 5, []int{1199}, false},
		{other, "message", 5, nil, false},
		{nil, "nothing like it", 5, nil, false},
	} {
		ms, more, err := s.Search(ctx, c.contact, c.query, c.limit, nil)
		var want []string
		for _, i := range c.want {
			want = append(want, string(mid(i)))
		}
		if err != nil || more != c.more || fmt.Sprint(ids(ms)) != fmt.Sprint(want) {
			t.Errorf("%q: %v more=%v %v", c.query, ids(ms), more, err)
		}
	}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := s.Search(stopped, nil, "x", 5, nil); err == nil {
		t.Error("a cancelled search went on")
	}
	for _, f := range []string{DBFile, DBFile + "-wal"} { // no plain-text index on disk
		if b, err := os.ReadFile(filepath.Join(dir, f)); err == nil && (bytes.Contains(b, []byte("KÖLN")) || bytes.Contains(b, []byte("köln"))) { //nolint:gosec // test dir
			t.Errorf("%s holds plain text", f)
		}
	}
}
