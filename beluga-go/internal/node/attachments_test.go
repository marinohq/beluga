package node

import (
	"context"
	"encoding/hex"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"lukechampine.com/blake3"

	"github.com/marinohq/beluga/beluga-go/internal/identity"
	"github.com/marinohq/beluga/beluga-go/internal/store"
	"github.com/marinohq/beluga/beluga-go/internal/wire"
)

// A sent file is an item of the conversation on both sides, with the local path where the file is.
func TestFileIsConversationItem(t *testing.T) {
	t.Parallel()
	a, b := newNode(t), newNode(t)
	befriend(t, a, b)
	src := filepath.Join(t.TempDir(), "Holiday.JPG")
	if err := os.WriteFile(src, []byte("not really a jpeg"), 0o600); err != nil {
		t.Fatal(err)
	}
	in, cancelIn := a.Subscribe()
	defer cancelIn()
	out, err := b.SendFile(context.Background(), "alice", src)
	if err != nil {
		t.Fatal(err)
	}
	ev := waitEvent(t, in, "chat.message")
	msg := ev["message"].(map[string]any)
	file, ok := msg["file"].(map[string]any)
	if !ok || file["name"] != "Holiday.JPG" || file["mime"] != "image/jpeg" || msg["state"] != store.StateReceived || msg["text"] != "" {
		t.Fatalf("incoming item %v", msg)
	}
	if got, err := os.ReadFile(file["path"].(string)); err != nil || string(got) != "not really a jpeg" {
		t.Fatalf("item path: %v", err)
	}

	sent, err := b.History("alice")
	if err != nil || len(sent) != 1 {
		t.Fatalf("sender history %v %v", sent, err)
	}
	m := sent[0]
	if m.File == nil || m.State != store.StateDelivered || !m.Outgoing || m.File.Path != src || hex.EncodeToString(m.ID) != out["id"] {
		t.Fatalf("sender item %+v (result %v)", m, out)
	}
	got, err := a.History(identity.Short(b.id.NodeID()))
	if err != nil || len(got) != 1 || got[0].File == nil || got[0].File.Size != 17 {
		t.Fatalf("receiver history %v %v", got, err)
	}
}

// A file to a contact that can't be reached waits in the conversation, for the outbox to send it later.
func TestFileWaitingItem(t *testing.T) {
	t.Parallel()
	a, b := newNode(t), newNode(t)
	befriend(t, a, b)
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(src, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), sendTimeout)
	defer cancel()
	if out, err := b.SendFile(ctx, "alice", src); err != nil || out["state"] != store.StateWaiting {
		t.Fatalf("a file to an offline contact must wait, not fail: %v %v", out, err)
	}
	h, err := b.History("alice")
	if err != nil || len(h) != 1 || h[0].State != store.StateWaiting || h[0].File == nil {
		t.Fatalf("history %+v %v", h, err)
	}
	if p, _ := b.store.Pending(context.Background(), nil); len(p) != 0 {
		t.Fatal("a waiting file must not be retried as a chat message")
	}
	if !b.isWaiting(a.id.PublicKey()) {
		t.Fatal("the outbox doesn't know the contact has a file waiting")
	}
}

// A file still sending when the node stopped waits to be sent again at the next start.
func TestFileSendingWaitsAfterRestart(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	n, err := New(Config{DataDir: dir, Listen: loopback})
	if err != nil {
		t.Fatal(err)
	}
	other := newNode(t)
	befriend(t, other, n)
	item := store.Message{
		ID: []byte("0123456789abcdef"), Contact: other.id.PublicKey(), Outgoing: true, State: store.StateSending,
		File: &store.File{Name: "a.bin", Size: 1},
	}
	if _, err := n.store.AddMessage(context.Background(), item); err != nil {
		t.Fatal(err)
	}
	if err := n.Close(); err != nil {
		t.Fatal(err)
	}
	n, err = New(Config{DataDir: dir, Listen: loopback})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = n.Close() }()
	h, err := n.History("alice")
	if err != nil || len(h) != 1 || h[0].State != store.StateWaiting {
		t.Fatalf("history after restart %+v %v", h, err)
	}
}

// mimeCases are the same in beluga-py/tests/unit/test_mime.py.
var mimeCases = map[string]string{
	"a.png": "image/png", "B.JPEG": "image/jpeg", "c.webp": "image/webp", "d": "", "e.txt": "text/plain",
	"photo.heic": "image/heic", "backup.tar.gz": "application/gzip", "x.bz2": "application/x-bzip2", ".png": "",
	"a.": "", "": "", "a.unknown": "", "a.g\u0130f": "", "a.m\u212av": "", "a b.PdF": "application/pdf", "dir.png/x": "",
}

func TestMimeOf(t *testing.T) {
	t.Parallel()
	for name, want := range mimeCases {
		if got := mimeOf(name); got != want {
			t.Errorf("mimeOf(%q) = %q, want %q", name, got, want)
		}
	}
}

// The table is the one in spec/local-api.md, so both nodes and every platform say the same.
func TestMimeTableMatchesSpec(t *testing.T) {
	t.Parallel()
	spec := string(readFile(t, filepath.Join("..", "..", "..", "spec", "local-api.md")))
	_, spec, ok := strings.Cut(strings.ReplaceAll(spec, "\r\n", "\n"), "### Media types")
	if !ok {
		t.Fatal("no Media types section")
	}
	want := map[string]string{}
	for _, row := range regexp.MustCompile("(?m)^\\| `([^`]+/[^`]+)` \\| (.+) \\|$").FindAllStringSubmatch(spec, -1) {
		for _, ext := range strings.Split(row[2], ", ") {
			want[strings.Trim(ext, "`")] = row[1]
		}
	}
	if len(want) < 40 || !maps.Equal(want, mimeTypes) {
		t.Fatalf("spec %d entries, table %d", len(want), len(mimeTypes))
	}
}

// A waiting file goes by itself, as the same item, once the contact shows up; RetryFile is the manual "try now", and
// one item never runs two transfers at once.
func TestWaitingFileGoesWhenContactShowsUp(t *testing.T) {
	t.Parallel()
	a, b := newNode(t), newNode(t)
	befriend(t, a, b)
	src := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(src, []byte("retry me"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Make the first attempt fail: the contact's addresses point nowhere for a moment.
	c, _ := b.find("alice")
	good := c.Hints
	disconnect(t, b, a) // first: a connected contact may still send its HINTS
	if _, err := b.store.SetHints(context.Background(), c.Pub, []string{"/ip4/127.0.0.1/tcp/1"}); err != nil {
		t.Fatal(err)
	}
	b.host.Peerstore().ClearAddrs(a.host.ID())
	ctx, cancel := context.WithTimeout(context.Background(), sendTimeout)
	defer cancel()
	if out, err := b.SendFile(ctx, "alice", src); err != nil || out["state"] != store.StateWaiting {
		t.Fatalf("the contact stayed reachable through another path: %v %v", out, err)
	}
	h, _ := b.History("alice")
	if h[0].State != store.StateWaiting {
		t.Fatalf("state %s", h[0].State)
	}
	id := hex.EncodeToString(h[0].ID)
	if _, err := b.RetryFile(context.Background(), "alice", "00"); err == nil {
		t.Fatal("retry of an unknown item succeeded")
	}
	if !b.claimItem(h[0].ID) {
		t.Fatal("claim")
	}
	if _, err := b.RetryFile(context.Background(), "alice", id); err == nil {
		t.Fatal("a second transfer of an item in flight started")
	}
	b.releaseItem(h[0].ID)

	events, stop := b.Subscribe()
	defer stop()
	if _, err := b.store.SetHints(context.Background(), c.Pub, good); err != nil {
		t.Fatal(err)
	}
	b.showedUp(c.Pub)
	for {
		ev := waitEvent(t, events, "chat.state")
		if m := ev["message"].(map[string]any); m["id"] == id && m["state"] == store.StateDelivered {
			break
		}
	}
	h, _ = b.History("alice")
	if len(h) != 1 || h[0].State != store.StateDelivered {
		t.Fatalf("history after the contact came back %+v", h)
	}
	if _, err := b.RetryFile(context.Background(), "alice", id); err == nil {
		t.Fatal("a delivered file was sent again")
	}
	got, _ := a.History(identity.Short(b.id.NodeID()))
	if len(got) != 1 || got[0].File == nil {
		t.Fatalf("receiver history %+v", got)
	}
}

// A round of retries holds a list of waiting items: one that was delivered meanwhile (the user's "try now") must not
// be sent again from that stale copy.
func TestResendOfStaleItemIsRefused(t *testing.T) {
	t.Parallel()
	a, b := newNode(t), newNode(t)
	befriend(t, a, b)
	src := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(src, []byte("once"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, _ := b.find("alice")
	item := store.Message{
		ID: []byte("stale-stale-stal"), Contact: c.Pub, Outgoing: true, State: store.StateWaiting, SentAtMS: 1,
		File: &store.File{Name: "notes.txt", Size: 4, Path: src},
	}
	if _, err := b.store.AddMessage(context.Background(), item); err != nil {
		t.Fatal(err)
	}
	for i := range 2 { // the second call still holds the item as "waiting"
		_, err := b.resend(context.Background(), c, item)
		if (err == nil) != (i == 0) {
			t.Fatalf("resend %d: %v", i, err)
		}
	}
	if h, _ := a.History(identity.Short(b.id.NodeID())); len(h) != 1 {
		t.Fatalf("the contact got the file %d times", len(h))
	}
	if h, _ := b.History("alice"); len(h) != 1 || h[0].State != store.StateDelivered {
		t.Fatalf("item %+v", h)
	}
}

// QA H3: a file the receiver couldn't record isn't done. The sender keeps it waiting, nothing stays on the receiver's
// disk, and the next attempt makes one item.
func TestUnstoredFileIsSentAgain(t *testing.T) {
	t.Parallel()
	a, b := newNode(t), newNode(t)
	befriend(t, a, b)
	src := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(src, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	execSQL(t, a, `CREATE TRIGGER full BEFORE INSERT ON messages BEGIN SELECT RAISE(ABORT, 'disk'); END`)
	out, err := b.SendFile(context.Background(), "alice", src)
	if err != nil || out["state"] != store.StateWaiting {
		t.Fatalf("%v %v", out, err)
	}
	dir := filepath.Join(a.cfg.DataDir, "downloads")
	if des, _ := os.ReadDir(dir); len(des) != 0 {
		t.Fatalf("left behind: %v", des)
	}
	execSQL(t, a, `DROP TRIGGER full`)
	out, err = b.RetryFile(context.Background(), "alice", out["id"].(string))
	if err != nil || out["state"] != store.StateDelivered {
		t.Fatalf("%v %v", out, err)
	}
	if h, _ := a.History(identity.Short(b.id.NodeID())); len(h) != 1 {
		t.Fatalf("%d items", len(h))
	}
	if des, _ := os.ReadDir(dir); len(des) != 1 {
		t.Fatalf("files: %v", des)
	}
}

// "Delivered" means the receiver has the file and its item, with nothing left to happen on its side.
func TestDeliveredMeansRecorded(t *testing.T) {
	t.Parallel()
	a, b := newNode(t), newNode(t)
	befriend(t, a, b)
	src := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(src, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := range 20 {
		if _, err := b.SendFile(context.Background(), "alice", src); err != nil {
			t.Fatal(err)
		}
		if h, _ := a.History(identity.Short(b.id.NodeID())); len(h) != i+1 {
			t.Fatalf("delivered %d, recorded %d", i+1, len(h))
		}
	}
}

// A file that was saved and recorded, but whose FILE_DONE didn't reach the sender, isn't received a second time.
func TestUnheardDoneMakesNoSecondCopy(t *testing.T) {
	t.Parallel()
	a, b := newNode(t), newNode(t)
	befriend(t, a, b)
	src := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(src, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := b.SendFile(context.Background(), "alice", src); err != nil {
		t.Fatal(err)
	}
	h, _ := a.History(identity.Short(b.id.NodeID()))
	sum := blake3.Sum256([]byte("x"))
	offer := &wire.FileOffer{Name: "notes.txt", Size: 1, BLAKE3: sum[:]}
	a.unheard.add(b.id.PublicKey(), offer, h[0].File.Path, time.Now()) // as if the FILE_DONE had been lost
	for _, want := range []int{1, 2} {                                 // only the resend is recognised, not a later copy
		if out, err := b.SendFile(context.Background(), "alice", src); err != nil || out["state"] != store.StateDelivered {
			t.Fatalf("%v %v", out, err)
		}
		if h, _ := a.History(identity.Short(b.id.NodeID())); len(h) != want {
			t.Fatalf("%d items, want %d", len(h), want)
		}
	}
}

func TestUnheardIsBounded(t *testing.T) {
	t.Parallel()
	var u unheard
	now := time.Now()
	path := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	offer := func(i int) *wire.FileOffer {
		return &wire.FileOffer{Name: "f", BLAKE3: []byte(strconv.Itoa(i))}
	}
	for i := range 2 * maxUnheard {
		u.add([]byte("ana"), offer(i), path, now)
	}
	if u.take([]byte("ana"), offer(0), now) || !u.take([]byte("ana"), offer(2*maxUnheard-1), now) {
		t.Fatal("the newest are kept")
	}
	last := offer(2*maxUnheard - 2)
	if u.take([]byte("bob"), last, now) {
		t.Fatal("another contact's file")
	}
	if u.take([]byte("ana"), last, now.Add(unheardFor+time.Second)) {
		t.Fatal("too old")
	}
	u.add([]byte("ana"), last, path, now)
	_ = os.Remove(path)
	if u.take([]byte("ana"), last, now) {
		t.Fatal("the user deleted the file: it has to come again")
	}
}
