package node

import (
	"context"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/identity"
	"github.com/marinohq/beluga/beluga-go/internal/p2p"
	"github.com/marinohq/beluga/beluga-go/internal/store"
	"github.com/marinohq/beluga/beluga-go/internal/wire"
)

// pair makes alice and bob contacts and returns how each names the other.
func pair(t *testing.T) (alice, bob *Node, toBob, toAlice string) {
	t.Helper()
	alice, bob = newNode(t), newNode(t)
	befriend(t, bob, alice)
	return alice, bob, identity.Short(bob.id.NodeID()), identity.Short(alice.id.NodeID())
}

// eventually waits until ok holds for the conversation as who sees it.
func eventually(t *testing.T, who *Node, ref string, ok func([]Message) bool) []Message {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		ms, err := who.History(ref)
		if err != nil {
			t.Fatal(err)
		}
		if ok(ms) {
			return ms
		}
		if time.Now().After(deadline) {
			t.Fatalf("conversation never got there: %+v", ms)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestConversationLog(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	alice, bob, toBob, toAlice := pair(t)

	hi, err := alice.SendChat(ctx, toBob, "hi bob")
	if err != nil || hi.State != store.StateDelivered || hi.Lamport != 1 {
		t.Fatalf("hi: %+v %v", hi, err)
	}
	id := hex.EncodeToString(hi.ID)
	reply, err := bob.Send(ctx, toAlice, Draft{Text: "hi alice", ReplyTo: hi.ID})
	if err != nil || reply.State != store.StateDelivered || reply.Lamport != 2 {
		t.Fatalf("reply: %+v %v", reply, err)
	}
	if _, err := bob.Send(ctx, toAlice, Draft{Sticker: &store.Sticker{Pack: 0, Index: 3}}); err != nil {
		t.Fatal(err)
	}
	if _, err := bob.React(ctx, toAlice, id, "🐋"); err != nil {
		t.Fatal(err)
	}
	if _, err := alice.Edit(ctx, toBob, id, "hi Bob"); err != nil {
		t.Fatal(err)
	}
	if _, err := bob.Edit(ctx, toAlice, id, "not yours"); err == nil {
		t.Fatal("bob edited alice's message")
	}

	got := eventually(t, bob, toAlice, func(ms []Message) bool {
		return len(ms) == 3 && ms[0].Text == "hi Bob" && ms[0].Edited
	})
	if got[0].Mine == nil || got[0].Mine.Emoji != "🐋" || got[2].Sticker == nil || got[2].Sticker.Index != 3 {
		t.Fatalf("bob's view: %+v", got)
	}
	got = eventually(t, alice, toBob, func(ms []Message) bool {
		return len(ms) == 3 && ms[0].Theirs != nil && ms[0].Theirs.Emoji == "🐋"
	})
	if string(got[1].ReplyTo) != string(hi.ID) || got[1].Text != "hi alice" {
		t.Fatalf("alice's view of the reply: %+v", got[1])
	}

	// Delete for both leaves a mark on both sides.
	if _, err := alice.DeleteForBoth(ctx, toBob, id); err != nil {
		t.Fatal(err)
	}
	eventually(t, bob, toAlice, func(ms []Message) bool { return ms[0].Deleted && ms[0].Text == "" && ms[0].Mine == nil })
	mine, _ := alice.History(toBob)
	if p := mine[0].Public(); p["deleted"] != true || p["text"] != "" || p["reactions"] != nil {
		t.Fatalf("alice's own view after deleting: %v", p)
	}
}

func TestReadReceiptsNeedBothSides(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	alice, bob, toBob, toAlice := pair(t)
	m, err := alice.SendChat(ctx, toBob, "did you read this?")
	if err != nil {
		t.Fatal(err)
	}
	read := func() bool {
		ms, _ := alice.History(toBob)
		return len(ms) == 1 && ms[0].State == stateRead
	}

	// Off by default: bob reading sends nothing.
	if _, err := bob.ReadChat(ctx, toAlice, ""); err != nil {
		t.Fatal(err)
	}
	if es, _ := bob.store.PendingEvents(ctx, nil); len(es) != 0 || bob.Receipts() {
		t.Fatalf("receipts off, but %d events", len(es))
	}

	// Bob turns them on, alice hasn't: bob's READ arrives, and alice doesn't show it.
	if _, err := bob.SetReceipts(ctx, true); err != nil {
		t.Fatal(err)
	}
	if _, err := bob.ReadChat(ctx, toAlice, ""); err != nil {
		t.Fatal(err)
	}
	eventually(t, bob, toAlice, func([]Message) bool { es, _ := bob.store.PendingEvents(ctx, nil); return len(es) == 0 })
	if read() {
		t.Fatal("alice shows a receipt with receipts off")
	}

	// Both on: the next READ shows.
	if _, err := alice.SetReceipts(ctx, true); err != nil {
		t.Fatal(err)
	}
	if _, err := bob.ReadChat(ctx, toAlice, hex.EncodeToString(m.ID)); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for !read() {
		if time.Now().After(deadline) {
			t.Fatal("the receipt never showed")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// An edit that arrives before its message is kept aside and applied when the message comes.
// A file is one item with one ID on both sides (the offer's file_id), so reactions and replies can name it.
func TestFileTargets(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	alice, bob, toBob, toAlice := pair(t)
	src := filepath.Join(t.TempDir(), "map.txt")
	if err := os.WriteFile(src, []byte("north"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := alice.SendFile(ctx, toBob, src)
	if err != nil || f["state"] != store.StateDelivered {
		t.Fatalf("%v %v", f, err)
	}
	id := f["id"].(string)
	got := eventually(t, bob, toAlice, func(ms []Message) bool { return len(ms) == 1 })
	if hex.EncodeToString(got[0].ID) != id || got[0].File == nil {
		t.Fatalf("bob's item %x, alice's %s", got[0].ID, id)
	}
	if _, err := bob.React(ctx, toAlice, id, "👍"); err != nil {
		t.Fatal(err)
	}
	if _, err := bob.Send(ctx, toAlice, Draft{Text: "thanks", ReplyTo: got[0].ID}); err != nil {
		t.Fatal(err)
	}
	mine := eventually(t, alice, toBob, func(ms []Message) bool {
		return len(ms) == 2 && ms[0].Theirs != nil && ms[0].Theirs.Emoji == "👍"
	})
	if hex.EncodeToString(mine[1].ReplyTo) != id {
		t.Fatalf("the reply names %x, not the file %s", mine[1].ReplyTo, id)
	}
	if _, err := bob.Edit(ctx, toAlice, id, "x"); err == nil {
		t.Fatal("a file was edited")
	}
}

func TestEarlyEventWaitsForItsMessage(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	alice, bob, _, toAlice := pair(t)
	id := []byte("0123456789abcdef")
	pub := alice.id.PublicKey()
	if err := bob.receive(pub, []byte("edit-edit-edit-e"), &wire.Edit{Target: id, Text: "fixed", Lamport: 2}); err != nil {
		t.Fatal(err)
	}
	if err := bob.receive(pub, id, &wire.Text{Text: "fixd", SentAtMS: 1, Lamport: 1}); err != nil {
		t.Fatal(err)
	}
	ms, err := bob.History(toAlice)
	if err != nil || len(ms) != 1 || ms[0].Text != "fixed" || !ms[0].Edited {
		t.Fatalf("%+v %v", ms, err)
	}
	if c, _ := bob.store.Get(pub); c.Lamport != 2 {
		t.Fatalf("counter %d after seeing 2", c.Lamport)
	}
	if l, _ := bob.store.Tick(ctx, pub); l != 3 {
		t.Fatalf("bob's next message would carry %d", l)
	}
}

// A contact that only speaks 0.2.0 gets texts without replies and stickers as text; events don't go, and the user's
// clients hear why.
func TestTalkingToAnOlderNode(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	alice, bob := newNode(t), newNode(t)
	bob.host.RemoveStreamHandler(p2p.ProtoChatLog) // bob is a 0.2.0 node, from the start
	befriend(t, bob, alice)
	toBob, toAlice := identity.Short(bob.id.NodeID()), identity.Short(alice.id.NodeID())
	events, cancel := alice.Subscribe()
	defer cancel()

	m, err := alice.SendChat(ctx, toBob, "hello old friend")
	if err != nil || m.State != store.StateDelivered {
		t.Fatalf("%+v %v", m, err)
	}
	if _, err := alice.Send(ctx, toBob, Draft{Sticker: &store.Sticker{Index: 1}, ReplyTo: m.ID}); err != nil {
		t.Fatal(err)
	}
	ms := eventually(t, bob, toAlice, func(ms []Message) bool { return len(ms) == 2 })
	if ms[0].Lamport != 0 || ms[1].Text != "[sticker]" || ms[1].ReplyTo != nil {
		t.Fatalf("what bob got: %+v", ms)
	}
	if _, err := alice.React(ctx, toBob, hex.EncodeToString(m.ID), "👍"); err != nil {
		t.Fatal(err)
	}
	ev := waitEvent(t, events, "chat.too_old")
	if ev["event"] != "react" {
		t.Fatalf("too_old: %v", ev)
	}
	if es, _ := alice.store.PendingEvents(ctx, nil); len(es) != 0 {
		t.Fatal("an event for an old node stayed queued")
	}
}
