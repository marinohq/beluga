package node

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/store"
)

func smallAutoAccept(t *testing.T) (a, b *Node, send func(name string, size int) (map[string]any, error)) {
	t.Helper()
	a, err := New(Config{DataDir: t.TempDir(), Listen: loopback, AutoAccept: 10})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	b = newNode(t)
	befriend(t, a, b)
	dir := t.TempDir()
	return a, b, func(name string, size int) (map[string]any, error) {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, make([]byte, size), 0o600); err != nil {
			t.Error(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		return b.SendFile(ctx, "alice", path)
	}
}

// Offers that wait for the user's answer don't hold the slots of files that need none.
func TestUnansweredOffersDontBlockOtherFiles(t *testing.T) {
	t.Parallel()
	a, _, send := smallAutoAccept(t)
	events, stop := a.Subscribe()
	defer stop()
	type result struct {
		out map[string]any
		err error
	}
	done := make(chan result, maxIncomingPerContact)
	for i := range maxIncomingPerContact {
		go func() {
			out, err := send("big"+strconv.Itoa(i), 100)
			done <- result{out, err}
		}()
	}
	var tids []string
	for range maxIncomingPerContact {
		tids = append(tids, waitEvent(t, events, "file.offer")["transfer"].(string))
	}
	// Delivered while every offer still waits for an answer: no clock needed. Had the small file waited behind them,
	// it would still be waiting (nobody answers them until after this) and send would end pending or time out.
	if out, err := send("small", 1); err != nil || out["state"] != store.StateDelivered {
		t.Fatalf("a small file waited behind unanswered offers: %v %v", out, err)
	}
	select {
	case r := <-done:
		t.Fatalf("an offer ended before anyone answered it: %v %v", r.out, r.err)
	default:
	}
	for _, tid := range tids {
		if _, err := a.AcceptFile(tid, true); err != nil {
			t.Fatal(err)
		}
	}
	for range maxIncomingPerContact {
		if r := <-done; r.err != nil || r.out["state"] != store.StateDelivered {
			t.Fatalf("%v %v", r.out, r.err)
		}
	}
}

// Too many unanswered offers of one contact: the next one waits on the sender's side. Busy is not "declined", and not a
// broken transfer either.
func TestBusyIsNotDeclined(t *testing.T) {
	t.Parallel()
	a, b, send := smallAutoAccept(t)
	events, stop := a.Subscribe()
	defer stop()
	for i := range maxOffersPerContact {
		go func() { _, _ = send("big"+strconv.Itoa(i), 100) }()
	}
	for range maxOffersPerContact {
		waitEvent(t, events, "file.offer")
	}
	out, err := send("one more", 100)
	if err != nil || out["state"] != store.StateWaiting {
		t.Fatalf("%v %v", out, err)
	}
	h, _ := b.History("alice")
	for _, m := range h {
		if m.File.Name == "one more" && m.File.Attempts != 0 {
			t.Fatalf("counted as a broken transfer: %+v", m.File)
		}
	}
	if !b.isWaiting(a.id.PublicKey()) {
		t.Fatal("not on the outbox's schedule")
	}
}

// A full disk is a reason to try later; a file above the limit never fits.
func TestFullDiskIsNotDeclined(t *testing.T) {
	t.Parallel()
	a, b, send := smallAutoAccept(t)
	a.freeSpace = func(string) (uint64, bool) { return diskReserve, true }
	if out, err := send("x", 1); err != nil || out["state"] != store.StateWaiting {
		t.Fatalf("%v %v", out, err)
	}
	a.freeSpace = func(string) (uint64, bool) { return 1 << 40, true }
	h, _ := b.History("alice")
	if out, err := b.RetryFile(context.Background(), "alice", Message{h[0].Message}.Public()["id"].(string)); err != nil || out["state"] != store.StateDelivered {
		t.Fatalf("%v %v", out, err)
	}
	a.cfg.MaxFileSize = 1
	if _, err := send("y", 5); err == nil {
		t.Fatal("a file above the limit was not refused")
	}
}

// A transfer that ends after its contact was removed leaves nothing on the schedule and nothing in the store.
func TestRemovedContactLeavesNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, b, send := smallAutoAccept(t)
	events, stop := a.Subscribe()
	defer stop()
	done := make(chan struct{})
	go func() { defer close(done); _, _ = send("big", 100) }()
	tid := waitEvent(t, events, "file.offer")["transfer"].(string)
	pub := a.id.PublicKey()
	if _, err := b.RemoveContact(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.AcceptFile(tid, false); err != nil {
		t.Fatal(err)
	}
	<-done
	b.wait(pub) // as a failed delivery that was running would have done
	if b.isWaiting(pub) {
		t.Fatal("a removed contact was scheduled")
	}
	n, err := b.store.AddContactMessage(ctx, store.Message{ID: []byte("late-late-late-l"), Contact: pub, Text: "late", State: store.StateReceived})
	if err == nil || n {
		t.Fatal("a message of a removed contact was stored")
	}
	if ms, _ := b.store.History(ctx, pub, 10); len(ms) != 0 {
		t.Fatalf("%d rows left", len(ms))
	}
}

// A contact can't fill the store: above its budget (or when the disk is short) messages aren't acknowledged, so
// they wait on its side.
func TestChatBudget(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, b := newNode(t), newNode(t)
	befriend(t, a, b)
	a.chatBudgets.set(chatBurst/1000, 0.0001)
	text := make([]byte, 4000)
	for i := range text {
		text[i] = 'x'
	}
	delivered := 0
	for range 6 {
		m, err := b.SendChat(ctx, "alice", string(text))
		if err != nil {
			t.Fatal(err)
		}
		if m.State == store.StateDelivered {
			delivered++
		}
	}
	h, _ := a.History(identityShort(b))
	if delivered == 0 || delivered == 6 || len(h) != delivered {
		t.Fatalf("delivered %d, stored %d", delivered, len(h))
	}
	a.chatBudgets.set(chatBurst, chatRate)
	if err := b.flush(ctx, a.id.PublicKey()); err != nil {
		t.Fatal(err)
	}
	if h, _ := a.History(identityShort(b)); len(h) != 6 {
		t.Fatalf("stored %d of 6 once there was room", len(h))
	}
	a.freeSpace = func(string) (uint64, bool) { return chatDiskReserve - 1, true }
	if m, err := b.SendChat(ctx, "alice", "disk full"); err != nil || m.State != store.StatePending {
		t.Fatalf("%v %v", m.State, err)
	}
}

// The budget is generous: a long backlog of ordinary messages goes through at once.
func TestChatBudgetAllowsABacklog(t *testing.T) {
	t.Parallel()
	var c chatBudgets
	c.set(chatBurst, chatRate)
	now := time.Unix(1000, 0)
	for i := range 20_000 {
		if !c.allow([]byte("ana"), 200, now) {
			t.Fatalf("message %d refused", i)
		}
	}
	for c.allow([]byte("ana"), 16<<10, now) {
	}
	if !c.allow([]byte("bob"), 16<<10, now) {
		t.Fatal("one contact used up another's budget")
	}
	if !c.allow([]byte("ana"), 16<<10, now.Add(2*time.Second)) {
		t.Fatal("not refilled")
	}
}

// All contacts together: what one answer frees, another contact can use.
func TestOpenOffersOfAllContactsAreBounded(t *testing.T) {
	t.Parallel()
	n := newNode(t)
	contact := func(i int) []byte { return []byte{byte(i), byte(i >> 8)} } //nolint:gosec // small
	var release []func()
	for i := range maxOffersTotal {
		r, ok := n.admitOffer(contact(i))
		if !ok {
			t.Fatalf("no place for offer %d", i)
		}
		release = append(release, r)
	}
	for round := range 3 {
		if _, ok := n.admitOffer(contact(maxOffersTotal)); ok {
			t.Fatal("above the limit")
		}
		release[round]()
		r, ok := n.admitOffer(contact(maxOffersTotal + 1 + round))
		if !ok {
			t.Fatal("what was freed can't be used")
		}
		release[round] = r
	}
	for _, r := range release {
		r()
	}
	if n.openOffersTotal != 0 || len(n.openOffers) != 0 {
		t.Fatalf("%d, %v left", n.openOffersTotal, n.openOffers)
	}
}
