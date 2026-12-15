package node

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/discovery/invite"
	"github.com/marinohq/beluga/beluga-go/internal/identity"
	"github.com/marinohq/beluga/beluga-go/internal/store"
)

var loopback = []string{"/ip4/127.0.0.1/tcp/0"}

func newNode(t *testing.T) *Node {
	t.Helper()
	n, err := New(Config{DataDir: t.TempDir(), Listen: loopback})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = n.Close() })
	return n
}

func befriend(t *testing.T, a, b *Node) {
	t.Helper()
	uri, err := a.CreateInvite(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	c, err := b.AddContact(context.Background(), uri, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(c.Pub, a.id.PublicKey()) || !a.store.IsContact(b.id.PublicKey()) {
		t.Fatal("contacts not stored on both sides")
	}
}

func waitEvent(t *testing.T, ch <-chan Event, kind string) Event {
	t.Helper()
	timeout := time.After(10 * time.Second)
	for {
		select {
		case ev := <-ch:
			if ev["type"] == kind {
				return ev
			}
		case <-timeout:
			t.Fatalf("no %s event", kind)
		}
	}
}

func TestInviteOneTime(t *testing.T) {
	t.Parallel()
	a, b, c := newNode(t), newNode(t), newNode(t)
	uri, err := a.CreateInvite(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.AddContact(context.Background(), uri, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := c.AddContact(context.Background(), uri, ""); !errors.Is(err, ErrUser) {
		t.Fatalf("second redeem: %v", err)
	}
	// The Beluga that used it may redeem it again (its answer may have been lost: TestInviteAnswerLost).
	if _, err := b.AddContact(context.Background(), uri, ""); err != nil {
		t.Fatalf("the same Beluga again: %v", err)
	}
}

func TestInviteWrongIdentity(t *testing.T) {
	t.Parallel()
	a, b := newNode(t), newNode(t)
	other, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	inv := &invite.Invite{Pub: other.PublicKey(), Hints: a.Hints(), Secret: make([]byte, 16), Exp: 1 << 40}
	uri, err := inv.URI()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.AddContact(context.Background(), uri, ""); !errors.Is(err, ErrUser) {
		t.Fatalf("hints for another peer accepted: %v", err)
	}
}

func TestChatBothWays(t *testing.T) {
	t.Parallel()
	a, b := newNode(t), newNode(t)
	befriend(t, a, b)
	events, cancel := a.Subscribe()
	defer cancel()
	m, err := b.SendChat(context.Background(), "alice", "hello belu")
	if err != nil {
		t.Fatal(err)
	}
	ev := waitEvent(t, events, "chat.message")
	if got := ev["message"].(map[string]any)["text"]; got != "hello belu" {
		t.Fatalf("got %v", got)
	}
	hist, err := b.History("alice")
	if err != nil || len(hist) != 1 || !bytes.Equal(hist[0].ID, m.ID) {
		t.Fatalf("history: %v %v", hist, err)
	}
	if m, err := a.SendChat(context.Background(), identity.Short(b.id.NodeID()), "hi back"); err != nil || m.State != store.StateDelivered {
		t.Fatal(err)
	}
}

func TestNonContactRefused(t *testing.T) {
	t.Parallel()
	a, b := newNode(t), newNode(t)
	// b knows a's address but a never added b: chat must fail.
	uri, err := a.CreateInvite(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	inv, err := invite.Parse(uri)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.store.Put(context.Background(), storeContact(inv.Pub, inv.Hints)); err != nil {
		t.Fatal(err)
	}
	m, err := b.SendChat(context.Background(), identity.Short(a.id.NodeID()), "let me in")
	if err != nil || m.State != store.StatePending {
		t.Fatalf("a non-contact's message must stay pending on its side: %v %v", m.State, err)
	}
	if hist, _ := a.History(identity.Short(b.id.NodeID())); len(hist) != 0 {
		t.Fatal("non-contact chat accepted")
	}
}

func TestFileTransfer(t *testing.T) {
	t.Parallel()
	for _, size := range []int{0, 1, 61440, 61441, 700_000} {
		a, b := newNode(t), newNode(t)
		befriend(t, a, b)
		src := filepath.Join(t.TempDir(), "photo.bin")
		data := make([]byte, size)
		_, _ = rand.Read(data)
		if err := os.WriteFile(src, data, 0o600); err != nil { //nolint:gosec // test temp dir
			t.Fatal(err)
		}
		events, cancel := a.Subscribe()
		sent, cancelSent := b.Subscribe()
		out, err := b.SendFile(context.Background(), "alice", src)
		if err != nil {
			t.Fatalf("size %d: %v", size, err)
		}
		st := waitEvent(t, sent, "file.started")
		cancelSent()
		if st["transfer"] != out["transfer"] || st["name"] != "photo.bin" || st["size"] != int64(size) || st["direction"] != "out" ||
			st["contact"] != identity.Short(a.id.NodeID()) {
			t.Fatalf("size %d: file.started %v, result %v", size, st, out)
		}
		ev := waitEvent(t, events, "file.done")
		cancel()
		got, err := os.ReadFile(ev["path"].(string))
		if err != nil || !bytes.Equal(got, data) {
			t.Fatalf("size %d: received file differs (%v)", size, err)
		}
		if parts, _ := filepath.Glob(filepath.Join(a.cfg.Downloads, ".*.part")); len(parts) != 0 {
			t.Fatalf("leftover part files: %v", parts)
		}
	}
}

func TestFileOverLimitDeclined(t *testing.T) {
	t.Parallel()
	a, err := New(Config{DataDir: t.TempDir(), Listen: loopback, MaxFileSize: 10})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	b := newNode(t)
	befriend(t, a, b)
	src := filepath.Join(t.TempDir(), "big.bin")
	if err := os.WriteFile(src, make([]byte, 11), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := b.SendFile(context.Background(), "alice", src); !errors.Is(err, ErrUser) {
		t.Fatalf("oversized file accepted: %v", err)
	}
}
