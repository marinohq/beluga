package store

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/discovery/invite"
)

var ctx = context.Background()

func key(t *testing.T) []byte {
	t.Helper()
	k := make([]byte, 32)
	_, _ = rand.Read(k)
	return k
}

func inAnHour() uint64 { return uint64(time.Now().Add(time.Hour).Unix()) } //nolint:gosec // a future time is positive

func pub(b byte) []byte { return bytes.Repeat([]byte{b}, 32) }

func open(t *testing.T, dir string, k []byte) *Store {
	t.Helper()
	s, err := Open(ctx, dir, k)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestReopenKeepsEverything(t *testing.T) {
	t.Parallel()
	dir, k := t.TempDir(), key(t)
	s := open(t, dir, k)
	if err := s.Put(ctx, Contact{Pub: pub(1), Name: "Alice", Hints: []string{"10.0.0.1:7400"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetProfileName(ctx, "Bob"); err != nil {
		t.Fatal(err)
	}
	inv := &invite.Invite{Pub: pub(9), Hints: []string{}, Secret: bytes.Repeat([]byte{7}, 16), Exp: inAnHour()}
	if err := s.AddInvite(ctx, inv); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddMessage(ctx, Message{ID: bytes.Repeat([]byte{1}, 16), Contact: pub(1), Text: "hello", State: StateReceived}); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()

	s = open(t, dir, k)
	c, ok := s.Get(pub(1))
	if !ok || c.Name != "Alice" || len(c.Hints) != 1 || s.ProfileName() != "Bob" {
		t.Fatalf("after reopen: %+v %v %q", c, ok, s.ProfileName())
	}
	if !s.HasLiveInvite(time.Now()) || s.HasLiveInvite(time.Now().Add(2*time.Hour)) {
		t.Fatal("live invite not seen, or seen after it expired")
	}
	if ok, err := s.Redeem(ctx, inv.Secret, pub(2), time.Now()); err != nil || !ok {
		t.Fatalf("invite lost: %v %v", ok, err)
	}
	if s.HasLiveInvite(time.Now()) {
		t.Fatal("a redeemed invite is still live")
	}
	hist, err := s.History(ctx, pub(1), 10)
	if err != nil || len(hist) != 1 || hist[0].Text != "hello" {
		t.Fatalf("history: %v %v", hist, err)
	}
}

func TestWrongKeyRefused(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := open(t, dir, key(t))
	_ = s.Close()
	if _, err := Open(ctx, dir, key(t)); !errors.Is(err, ErrWrongKey) {
		t.Fatalf("another identity's key opened the store: %v", err)
	}
}

// The database file must not show names, keys, hints, message text or invite secrets.
func TestNoPlaintextOnDisk(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := open(t, dir, key(t))
	p := pub(0xab)
	secret := []byte("SECRETSECRETSECR")
	_ = s.Put(ctx, Contact{Pub: p, Name: "Zanzibar", Hints: []string{"192.0.2.77:7400"}})
	_ = s.SetProfileName(ctx, "Quixotic")
	_ = s.AddInvite(ctx, &invite.Invite{Pub: pub(2), Hints: []string{}, Secret: secret, Exp: inAnHour()})
	_, _ = s.AddMessage(ctx, Message{ID: []byte("MSGIDMSGIDMSGID!"), Contact: p, Outgoing: true, Text: "rendezvous at the pier", State: StatePending})
	raw := readDir(t, dir) // while open: recent rows are in beluga.db-wal until a checkpoint
	if !bytes.Contains(raw, []byte("SQLite format 3")) {
		t.Fatal("no database read")
	}
	_ = s.Close()
	raw = append(raw, readDir(t, dir)...)
	for _, leak := range [][]byte{
		[]byte("Zanzibar"), []byte("Quixotic"), []byte("192.0.2.77"), []byte("rendezvous"), secret,
		[]byte("MSGIDMSGIDMSGID!"), p, []byte(hex.EncodeToString(p)),
	} {
		if bytes.Contains(raw, leak) {
			t.Errorf("database contains %q", leak)
		}
	}
}

func TestMessagesDedupeAndPending(t *testing.T) {
	t.Parallel()
	s := open(t, t.TempDir(), key(t))
	id := bytes.Repeat([]byte{3}, 16)
	m := Message{ID: id, Contact: pub(1), Outgoing: true, Text: "wait for me", State: StatePending}
	if added, err := s.AddMessage(ctx, m); err != nil || !added {
		t.Fatalf("first add: %v %v", added, err)
	}
	if added, _ := s.AddMessage(ctx, m); added {
		t.Fatal("same ID stored twice")
	}
	if _, err := s.AddMessage(ctx, Message{ID: id, Contact: pub(2), Text: "other conversation", State: StateReceived}); err != nil {
		t.Fatal(err)
	}
	pending, err := s.Pending(ctx, nil)
	if err != nil || len(pending) != 1 || pending[0].Text != "wait for me" {
		t.Fatalf("pending: %v %v", pending, err)
	}
	if err := s.SetState(ctx, pub(1), id, StateDelivered); err != nil {
		t.Fatal(err)
	}
	if pending, _ := s.Pending(ctx, pub(1)); len(pending) != 0 {
		t.Fatalf("still pending after delivery: %v", pending)
	}
	if hist, _ := s.History(ctx, pub(1), 10); len(hist) != 1 || hist[0].State != StateDelivered {
		t.Fatalf("history: %v", hist)
	}
}

func TestHistoryLimitKeepsNewest(t *testing.T) {
	t.Parallel()
	s := open(t, t.TempDir(), key(t))
	for i := range 5 {
		id := bytes.Repeat([]byte{byte(i + 1)}, 16)
		if _, err := s.AddMessage(ctx, Message{ID: id, Contact: pub(1), Text: string(rune('a' + i)), State: StateReceived}); err != nil {
			t.Fatal(err)
		}
	}
	hist, err := s.History(ctx, pub(1), 3)
	if err != nil || len(hist) != 3 || hist[0].Text != "c" || hist[2].Text != "e" {
		t.Fatalf("got %v %v", hist, err)
	}
}

// Data directories from before the database are migrated, and the JSON files removed.
func TestMigratesJSON(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("contacts.json", `[{"pub":"`+hex.EncodeToString(pub(5))+`","name":"Old Friend","hints":["10.0.0.5:7400"],"added_at":1700000000}]`)
	write("profile.json", `{"name":"Me"}`)
	inv := &invite.Invite{Pub: pub(9), Hints: []string{}, Secret: bytes.Repeat([]byte{4}, 16), Exp: inAnHour()}
	uri, err := inv.URI()
	if err != nil {
		t.Fatal(err)
	}
	write("invites.json", `["`+uri+`"]`)
	s := open(t, dir, key(t))
	c, ok := s.Get(pub(5))
	if !ok || c.Name != "Old Friend" || c.AddedAt != 1700000000 || s.ProfileName() != "Me" {
		t.Fatalf("migrated: %+v %v %q", c, ok, s.ProfileName())
	}
	if ok, _ := s.Redeem(ctx, inv.Secret, pub(2), time.Now()); !ok {
		t.Fatal("invite not migrated")
	}
	for _, f := range []string{"contacts.json", "invites.json", "profile.json"} {
		if _, err := os.Stat(filepath.Join(dir, f)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s left behind", f)
		}
	}
}

func TestVerifiedPersistsAndSurvivesReRedeem(t *testing.T) {
	t.Parallel()
	dir, k := t.TempDir(), key(t)
	s := open(t, dir, k)
	if err := s.Put(ctx, Contact{Pub: pub(2), Name: "Carol"}); err != nil {
		t.Fatal(err)
	}
	if c, err := s.SetVerified(ctx, pub(2), true); err != nil || !c.Verified || c.Public()["verified"] != true {
		t.Fatalf("SetVerified: %+v %v", c, err)
	}
	if err := s.Put(ctx, Contact{Pub: pub(2)}); err != nil { // a fresh invite redeemed again
		t.Fatal(err)
	}
	_ = s.Close()
	s = open(t, dir, k)
	if c, _ := s.Get(pub(2)); !c.Verified || c.Name != "Carol" {
		t.Fatalf("after reopen: %+v", c)
	}
	if _, err := s.SetVerified(ctx, pub(3), true); err == nil {
		t.Fatal("SetVerified on a stranger succeeded")
	}
}

// readDir concatenates every file in dir (the database, its WAL and shared-memory files).
func readDir(t *testing.T, dir string) []byte {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var all []byte
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(dir, e.Name())) //nolint:gosec // the test's own temp dir
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, b...)
	}
	return all
}

func TestWALFilesOwnerOnly(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := open(t, dir, key(t))
	if err := s.Put(ctx, Contact{Pub: pub(4), Name: "Dana"}); err != nil {
		t.Fatal(err)
	}
	var mode string
	if err := s.db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("journal_mode = %q, %v; want wal", mode, err)
	}
	for _, name := range []string{DBFile, DBFile + "-wal", DBFile + "-shm"} {
		fi, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 { // Windows: private through the folder's ACL
			t.Errorf("%s mode %o, want 600", name, fi.Mode().Perm())
		}
	}
}

func TestRemoveDeletesContactAndConversation(t *testing.T) {
	t.Parallel()
	dir, k := t.TempDir(), key(t)
	s := open(t, dir, k)
	for _, b := range []byte{5, 6} {
		if err := s.Put(ctx, Contact{Pub: pub(b), Name: fmt.Sprint("c", b)}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.AddMessage(ctx, Message{ID: bytes.Repeat([]byte{b}, 16), Contact: pub(b), Text: "x", State: StatePending}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Remove(ctx, pub(5)); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove(ctx, pub(5)); err == nil {
		t.Fatal("removed a contact twice")
	}
	_ = s.Close()
	s = open(t, dir, k)
	if s.IsContact(pub(5)) || !s.IsContact(pub(6)) {
		t.Fatal("wrong contact removed")
	}
	if h, _ := s.History(ctx, pub(5), 10); len(h) != 0 {
		t.Fatalf("history kept: %v", h)
	}
	if p, _ := s.Pending(ctx, pub(5)); len(p) != 0 {
		t.Fatalf("pending kept: %v", p)
	}
	if h, _ := s.History(ctx, pub(6), 10); len(h) != 1 {
		t.Fatal("other conversation lost")
	}
}

// The data folder's name is the user's. Characters that mean something in a URI must not make SQLite open another file.
func TestFolderNames(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	names := []string{"a#b", "a%41b", "aAb", "100%", "a b", "ä&c=d"}
	if runtime.GOOS != "windows" {
		names = append(names, "a?b", "a?mode=memory")
	}
	for _, name := range names {
		dir := filepath.Join(root, name)
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		s := open(t, dir, key(t))
		if fi, err := os.Stat(filepath.Join(dir, "beluga.db")); err != nil || fi.Size() == 0 {
			t.Errorf("%q: the database isn't in its folder: %v", name, err)
		}
		_ = s.Close()
	}
	des, err := os.ReadDir(root)
	if err != nil || len(des) != len(names) {
		t.Errorf("%d entries beside %d folders (%v)", len(des), len(names), err)
	}
}

// A redeemed invite answers its redeemer again until it expires, also after a restart, and nobody else; removing the
// contact ends that (spec §5.1).
func TestRedeemAgainBySameKey(t *testing.T) {
	t.Parallel()
	dir, k := t.TempDir(), key(t)
	s := open(t, dir, k)
	inv := &invite.Invite{Pub: pub(9), Hints: []string{}, Secret: bytes.Repeat([]byte{7}, 16), Exp: inAnHour()}
	if err := s.AddInvite(ctx, inv); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.Redeem(ctx, inv.Secret, pub(2), time.Now()); err != nil || !ok {
		t.Fatalf("first redeem: %v %v", ok, err)
	}
	if err := s.Put(ctx, Contact{Pub: pub(2)}); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	s = open(t, dir, k)
	if ok, err := s.Redeem(ctx, inv.Secret, pub(2), time.Now()); err != nil || !ok {
		t.Fatalf("the same key again, after a restart: %v %v", ok, err)
	}
	if ok, _ := s.Redeem(ctx, inv.Secret, pub(3), time.Now()); ok {
		t.Fatal("another key redeemed a used invite")
	}
	if ok, _ := s.Redeem(ctx, bytes.Repeat([]byte{8}, 16), pub(2), time.Now()); ok {
		t.Fatal("a secret never made was accepted")
	}
	if ok, _ := s.Redeem(ctx, inv.Secret, pub(2), time.Now().Add(2*time.Hour)); ok {
		t.Fatal("redeemed again after it expired")
	}
	if err := s.Remove(ctx, pub(2)); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.Redeem(ctx, inv.Secret, pub(2), time.Now()); ok {
		t.Fatal("a removed contact came back with its old invite")
	}
	_ = s.Close()
	if ok, _ := open(t, dir, k).Redeem(ctx, inv.Secret, pub(2), time.Now()); ok {
		t.Fatal("a removed contact came back with its old invite after a restart")
	}
}
