package node

import (
	"context"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p/core/network"

	"github.com/marinohq/beluga/beluga-go/internal/chat"
	"github.com/marinohq/beluga/beluga-go/internal/identity"
	"github.com/marinohq/beluga/beluga-go/internal/p2p"
	"github.com/marinohq/beluga/beluga-go/internal/store"
	"github.com/marinohq/beluga/beluga-go/internal/wire"
)

// Bob is away: Alice's messages wait as pending. When Bob comes back and writes to her, they go out at once, in
// order, and each one is announced as delivered (chat.state). Bob records each once.
func TestPendingDeliveredWhenContactShowsUp(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	alice := newNode(t)
	bobDir := t.TempDir()
	bob, err := New(Config{DataDir: bobDir, Listen: loopback})
	if err != nil {
		t.Fatal(err)
	}
	befriend(t, bob, alice) // alice names bob "alice"… so look bob up by ID
	bobID := identity.Short(bob.id.NodeID())
	_ = bob.Close()

	for _, text := range []string{"first", "second"} {
		m, err := alice.SendChat(ctx, bobID, text)
		if err != nil || m.State != store.StatePending {
			t.Fatalf("%s: %v %v", text, m.State, err)
		}
	}
	if pending, _ := alice.store.Pending(context.Background(), bob.id.PublicKey()); len(pending) != 2 {
		t.Fatalf("pending: %d", len(pending))
	}

	bob, err = New(Config{DataDir: bobDir, Listen: loopback}) // a new port: only his HINTS can tell her
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bob.Close() })
	states, cancel := alice.Subscribe()
	defer cancel()
	if m, err := bob.SendChat(ctx, identity.Short(alice.id.NodeID()), "I'm back"); err != nil {
		t.Fatal(err)
	} else {
		waitDelivered(t, bob, m)
	}
	for range 2 {
		waitEvent(t, states, "chat.state")
	}
	hist, err := bob.History(identity.Short(alice.id.NodeID()))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range hist {
		if !m.Outgoing {
			got = append(got, m.Text)
		}
	}
	if len(got) != 2 || got[0] != "first" || got[1] != "second" {
		t.Fatalf("bob received %v", got)
	}
	if pending, _ := alice.store.Pending(context.Background(), bob.id.PublicKey()); len(pending) != 0 {
		t.Fatalf("still pending: %d", len(pending))
	}
}

// History is stored: it survives a restart, with each message's state.
func TestHistorySurvivesRestart(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, err := New(Config{DataDir: dir, Listen: loopback})
	if err != nil {
		t.Fatal(err)
	}
	b := newNode(t)
	befriend(t, a, b)
	if m, err := b.SendChat(context.Background(), "alice", "remember me"); err != nil {
		t.Fatal(err)
	} else {
		waitDelivered(t, b, m)
	}
	time.Sleep(50 * time.Millisecond)
	_ = a.Close()
	a, err = New(Config{DataDir: dir, Listen: loopback})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()
	hist, err := a.History(identity.Short(b.id.NodeID()))
	if err != nil || len(hist) != 1 || hist[0].Text != "remember me" || hist[0].State != store.StateReceived {
		t.Fatalf("history after restart: %+v %v", hist, err)
	}
}

// holdFlush takes the per-contact flush lock, as a long-running flush would, until the returned func is called.
func holdFlush(n *Node, pub []byte) (release func()) {
	lock := n.contactLock(pub)
	_ = lock.lock(context.Background())
	return lock.unlock
}

// B2: a send while a flush to the same contact is stuck answers "pending" when the caller's context ends, instead of
// waiting for the flush to finish. The message isn't lost: the contact stays on the outbox's schedule.
func TestSendChatDuringStalledFlushHonoursContext(t *testing.T) {
	t.Parallel()
	alice := newNode(t)
	bob := newNode(t)
	befriend(t, bob, alice)
	bobID := identity.Short(bob.id.NodeID())
	pub := bob.id.PublicKey()
	_ = bob.Close()
	alice.wait(pub) // bob has pending messages, so a send goes through flush
	release := holdFlush(alice, pub)
	released := false
	defer func() {
		if !released {
			release()
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	type result struct {
		m   Message
		err error
	}
	done := make(chan result, 1)
	go func() {
		m, err := alice.SendChat(ctx, bobID, "are you there?")
		done <- result{m, err}
	}()
	select {
	case r := <-done:
		// It returned while the flush is still held: it can only have given up on its own context, since the flush
		// stays stuck until release below. No clock needed for that.
		if r.err != nil || r.m.State != store.StatePending {
			t.Fatalf("send: %v %v", r.m.State, r.err)
		}
	case <-time.After(patience):
		release()
		released = true
		<-done
		t.Fatal("SendChat waited for the stalled flush instead of its context")
	}
	if !alice.isWaiting(pub) {
		t.Fatal("contact dropped from the outbox schedule")
	}
	if p, _ := alice.store.Pending(context.Background(), pub); len(p) != 1 {
		t.Fatalf("pending: %d", len(p))
	}
}

// onChat replaces bob's chat handler: on runs for every message before its ACK goes out.
// onChat counts the chat streams bob is opened: all of them, and those that carried a message. A node also tells a
// contact it just reached its addresses, on a chat stream of their own with no message (addrbook.go); when that one
// comes depends on the runner's speed.
func onChat(bob *Node, on func(text string)) (opened, carried func() int) {
	var all, msgs atomic.Int32
	handle := func(raw network.Stream) {
		all.Add(1)
		s := p2pStream{raw}
		s.ExtendDeadline()
		first := true
		_ = chat.ServeLog(s, isLog(s), func(_ []byte, b wire.Body) error {
			if first {
				first = false
				msgs.Add(1)
			}
			switch b := b.(type) {
			case *wire.ChatMsg:
				on(b.Text)
			case *wire.Text:
				on(b.Text)
			}
			return nil
		}, func([]string) {})
		_ = raw.Close()
	}
	bob.host.SetStreamHandler(p2p.ProtoChat, handle)
	bob.host.SetStreamHandler(p2p.ProtoChatLog, handle)
	return func() int { return int(all.Load()) }, func() int { return int(msgs.Load()) }
}

func addPending(t *testing.T, n *Node, pub []byte, text string) {
	t.Helper()
	id := make([]byte, 16)
	copy(id, text)
	if _, err := n.store.AddMessage(context.Background(), store.Message{
		ID: id, Contact: pub, Outgoing: true, Text: text, SentAtMS: 1, State: store.StatePending,
	}); err != nil {
		t.Error(err)
	}
}

// A message stored while a flush is sending (its sender gave up waiting for the flush) goes out in the same round, on
// the same stream, and the contact is off the schedule afterwards.
func TestFlushSendsMessageStoredWhileSending(t *testing.T) {
	t.Parallel()
	alice, bob := newNode(t), newNode(t)
	befriend(t, bob, alice)
	pub := bob.id.PublicKey()
	var mu sync.Mutex
	var got []string
	_, streams := onChat(bob, func(text string) {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, text)
		if text == "first" {
			addPending(t, alice, pub, "second")
		}
	})
	addPending(t, alice, pub, "first")
	alice.wait(pub)
	if err := alice.flush(context.Background(), pub); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 2 || got[1] != "second" || streams() != 1 {
		t.Fatalf("received %v on %d streams", got, streams())
	}
	if alice.isWaiting(pub) {
		t.Fatal("contact still scheduled with nothing left to send")
	}
}

// A flush that keeps finding new messages ends with its context, and the rest stays scheduled.
func TestFlushIsBoundedByItsContext(t *testing.T) {
	t.Parallel()
	alice, bob := newNode(t), newNode(t)
	befriend(t, bob, alice)
	pub := bob.id.PublicKey()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var n atomic.Int32
	onChat(bob, func(string) {
		if n.Add(1) == 3 {
			cancel()
		}
		addPending(t, alice, pub, "m"+strconv.Itoa(int(n.Load())+10))
	})
	for i := range 10 { // one batch, so the limit must hold inside it too
		addPending(t, alice, pub, "m"+strconv.Itoa(i))
	}
	if err := alice.flush(ctx, pub); err == nil {
		t.Fatal("flush outlived its context")
	}
	if got := n.Load(); got != 3 {
		t.Fatalf("sent %d messages, 3 before the context ended", got)
	}
	if !alice.isWaiting(pub) {
		t.Fatal("the rest was dropped from the schedule")
	}
}

// A flush that gives up waiting for the running one leaves the contact scheduled, even if the running one just ended
// and cleared the schedule.
func TestFlushGivingUpKeepsContactScheduled(t *testing.T) {
	t.Parallel()
	alice, bob := newNode(t), newNode(t)
	befriend(t, bob, alice)
	pub := bob.id.PublicKey()
	defer holdFlush(alice, pub)()
	addPending(t, alice, pub, "late")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := alice.flush(ctx, pub); err == nil {
		t.Fatal("flush got a held lock")
	}
	if !alice.isWaiting(pub) {
		t.Fatal("pending message stranded: its contact isn't scheduled")
	}
}

// Messages that were delivered but whose ACK couldn't be recorded are retried later; waiting files don't wait for
// that, since the contact is plainly there.
func TestFlushUnrecordedAckKeepsScheduleAndSendsFiles(t *testing.T) {
	t.Parallel()
	alice, bob := newNode(t), newNode(t)
	befriend(t, bob, alice)
	pub := bob.id.PublicKey()
	src := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(src, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := alice.store.AddMessage(context.Background(), store.Message{
		ID: []byte("file-file-file-f"), Contact: pub, Outgoing: true, State: store.StateWaiting, SentAtMS: 1,
		File: &store.File{Name: "notes.txt", Size: 1, Path: src},
	}); err != nil {
		t.Fatal(err)
	}
	addPending(t, alice, pub, "hi")
	execSQL(t, alice, `CREATE TRIGGER no_ack BEFORE UPDATE ON messages
		WHEN OLD.pending = 1 BEGIN SELECT RAISE(ABORT, 'disk'); END`)
	events, stop := alice.Subscribe()
	defer stop()
	if err := alice.flush(context.Background(), pub); err != nil {
		t.Fatal(err)
	}
	if !alice.isWaiting(pub) {
		t.Fatal("an unrecorded ACK must be tried again")
	}
	waitEvent(t, events, "file.done")
}

// Messages written while a contact can't be reached don't push the next retry out: only scheduled retries back off
// (E15, testbed/partition.sh: twenty sends during a 15 s cut used to mean 15 minutes before anything moved).
func TestSendsDuringACutKeepTheSchedule(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	alice := newNode(t)
	bob, err := New(Config{DataDir: t.TempDir(), Listen: loopback})
	if err != nil {
		t.Fatal(err)
	}
	befriend(t, bob, alice)
	bobID := identity.Short(bob.id.NodeID())
	_ = bob.Close()
	for i := range 6 {
		if _, err := alice.SendChat(ctx, bobID, fmt.Sprint("during the cut ", i)); err != nil {
			t.Fatal(err)
		}
	}
	k := hex.EncodeToString(bob.id.PublicKey())
	alice.mu.Lock()
	b, at := alice.out.backoff[k], alice.out.waiting[k]
	alice.mu.Unlock()
	if b != firstBackoff || time.Until(at) > firstBackoff {
		t.Fatalf("backoff %v, next try in %v: want at most %v", b, time.Until(at).Round(time.Second), firstBackoff)
	}
	alice.retryAll() // the network changed: everyone waiting is due now
	alice.mu.Lock()
	at = alice.out.waiting[k]
	alice.mu.Unlock()
	if time.Until(at) > 0 {
		t.Fatal("not due after retryAll")
	}
}
