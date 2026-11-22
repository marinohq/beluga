package node

import (
	"context"
	"testing"
)

func TestRemoveContact(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, b := newNode(t), newNode(t)
	befriend(t, a, b) // b knows a as "alice"
	if _, err := b.SendChat(ctx, "alice", "hello"); err != nil {
		t.Fatal(err)
	}
	events, cancel := b.Subscribe()
	defer cancel()
	r, err := b.RemoveContact(ctx, "alice")
	if err != nil || r["removed"] != true {
		t.Fatalf("remove: %v %v", r, err)
	}
	waitEvent(t, events, "contact.removed")
	if b.store.IsContact(a.id.PublicKey()) {
		t.Fatal("still a contact")
	}
	if h, _ := b.store.History(ctx, a.id.PublicKey(), 10); len(h) != 0 {
		t.Fatal("conversation kept")
	}
	if _, err := b.RemoveContact(ctx, "alice"); err == nil {
		t.Fatal("removed twice")
	}
	// a still lists b, but b now refuses a's chat streams: the message stays pending at a.
	m, err := a.SendChat(ctx, identityShort(b), "are you there?")
	if err != nil {
		t.Fatal(err)
	}
	if m.State == "delivered" {
		t.Fatal("a removed contact's message was delivered")
	}
}
