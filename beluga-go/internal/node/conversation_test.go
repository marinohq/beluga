package node

import (
	"context"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUnreadAndRead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, b := newNode(t), newNode(t)
	befriend(t, a, b)
	ref := identityShort(b)
	events, stop := a.Subscribe()
	defer stop()
	first, err := b.SendChat(ctx, "alice", "one")
	if err != nil {
		t.Fatal(err)
	}
	if ev := waitEvent(t, events, "chat.message"); ev["unread"] != 1 {
		t.Fatalf("%v", ev)
	}
	if _, err := b.SendChat(ctx, "alice", "two"); err != nil {
		t.Fatal(err)
	}
	c, _ := a.store.Get(b.id.PublicKey())
	if v := a.View(c); v["unread"] != 2 {
		t.Fatalf("%v", v)
	}
	if r, err := a.ReadChat(ctx, ref, hex.EncodeToString(first.ID)); err != nil || r["unread"] != 1 {
		t.Fatalf("%v %v", r, err)
	}
	if ev := waitEvent(t, events, "chat.read"); ev["contact"] != ref || ev["unread"] != 1 {
		t.Fatalf("%v", ev) // the other clients of this node follow
	}
	if r, err := a.ReadChat(ctx, ref, ""); err != nil || r["unread"] != 0 {
		t.Fatalf("%v %v", r, err)
	}
	if _, err := a.ReadChat(ctx, ref, "00"); !errors.Is(err, ErrUser) {
		t.Fatalf("%v", err)
	}
	if c, _ := b.store.Get(a.id.PublicKey()); b.View(c)["unread"] != 0 {
		t.Fatal("own messages count as unread")
	}
}

func noSuchMessage(err error) bool {
	return errors.Is(err, ErrUser) && strings.Contains(err.Error(), "no such message")
}

func TestDeleteMessageHere(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, b := newNode(t), newNode(t)
	befriend(t, a, b)
	m, err := b.SendChat(ctx, "alice", "for both")
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(src, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := b.SendFile(ctx, "alice", src)
	if err != nil {
		t.Fatal(err)
	}
	events, stop := b.Subscribe()
	defer stop()
	fid, _ := hex.DecodeString(f["id"].(string))
	if !b.claimItem(fid) {
		t.Fatal("claim")
	}
	if _, err := b.DeleteMessage(ctx, "alice", f["id"].(string)); !errors.Is(err, ErrUser) {
		t.Fatalf("deleted an item whose file is being sent: %v", err)
	}
	b.releaseItem(fid)
	if !b.claimItem(m.ID) { // deleted by another call at the same time: there is no file in it
		t.Fatal("claim")
	}
	if _, err := b.DeleteMessage(ctx, "alice", hex.EncodeToString(m.ID)); !noSuchMessage(err) {
		t.Fatalf("%v", err)
	}
	b.releaseItem(m.ID)
	// IDs are lower-case hex, as the node gives them out (both nodes).
	for _, id := range []string{hex.EncodeToString(m.ID), f["id"].(string)} {
		up := strings.ToUpper(id)
		if up == id {
			continue // digits only
		}
		if _, err := b.DeleteMessage(ctx, "alice", up); !noSuchMessage(err) {
			t.Fatalf("%v", err)
		}
		if _, err := b.ReadChat(ctx, "alice", up); !noSuchMessage(err) {
			t.Fatalf("%v", err)
		}
	}
	for _, id := range []string{hex.EncodeToString(m.ID), f["id"].(string)} {
		if r, err := b.DeleteMessage(ctx, "alice", id); err != nil || r["deleted"] != true || r["id"] != id {
			t.Fatalf("%v %v", r, err)
		}
		if ev := waitEvent(t, events, "chat.deleted"); ev["id"] != id {
			t.Fatalf("%v", ev)
		}
	}
	if h, _ := b.History("alice"); len(h) != 0 {
		t.Fatalf("%d left", len(h))
	}
	if h, _ := a.History(identityShort(b)); len(h) != 2 { // for me only: nothing went on the wire
		t.Fatalf("the contact has %d", len(h))
	}
	if _, err := os.Stat(src); err != nil {
		t.Fatal("the user's file was deleted")
	}
	if _, err := b.DeleteMessage(ctx, "alice", "00"); !errors.Is(err, ErrUser) {
		t.Fatalf("%v", err)
	}
}

// A pending message that is deleted never goes.
func TestDeletePendingMessage(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, b := newNode(t), newNode(t)
	befriend(t, a, b)
	pub := a.id.PublicKey()
	addPending(t, b, pub, "take it back")
	p, _ := b.store.Pending(ctx, pub)
	if _, err := b.DeleteMessage(ctx, "alice", hex.EncodeToString(p[0].ID)); err != nil {
		t.Fatal(err)
	}
	b.wait(pub)
	if err := b.flush(ctx, pub); err != nil {
		t.Fatal(err)
	}
	if h, _ := a.History(identityShort(b)); len(h) != 0 {
		t.Fatal("a deleted message went out")
	}
}

func TestSearchMessages(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, b := newNode(t), newNode(t)
	befriend(t, a, b)
	for _, s := range []string{"Dinner on Friday?", "no", "friday it is"} {
		if _, err := b.SendChat(ctx, "alice", s); err != nil {
			t.Fatal(err)
		}
	}
	ms, more, err := b.Search(ctx, "", "FRIDAY", 10, nil)
	if err != nil || more || len(ms) != 2 || ms[0].Text != "friday it is" {
		t.Fatalf("%v %v %v", ms, more, err)
	}
	if ms, _, err = b.Search(ctx, "alice", "dinner", 10, nil); err != nil || len(ms) != 1 {
		t.Fatalf("%v %v", ms, err)
	}
	if _, _, err = b.Search(ctx, "nobody", "dinner", 10, nil); !errors.Is(err, ErrUser) {
		t.Fatalf("%v", err)
	}
}
