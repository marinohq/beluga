package node

import (
	"context"
	"testing"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/p2p"
	"github.com/marinohq/beluga/beluga-go/internal/store"
	"github.com/marinohq/beluga/beluga-go/internal/wire"
)

// A retried CHAT_MSG (same envelope ID, its first ACK lost) is ACKed again but recorded and announced once.
func TestDuplicateMessageRecordedOnce(t *testing.T) {
	t.Parallel()
	a, b := newNode(t), newNode(t)
	befriend(t, a, b)
	c, _ := b.store.Get(a.id.PublicKey())
	s, err := b.open(context.Background(), c.Pub, c.Hints, p2p.ProtoChat)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	env, err := wire.NewEnvelope(&wire.ChatMsg{Text: "once", SentAtMS: 1})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := wire.WriteMessage(s, env); err != nil {
			t.Fatal(err)
		}
		reply, err := wire.ReadMessage(s)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := wire.Expect[wire.ChatAck](reply); err != nil {
			t.Fatal(err)
		}
	}
	hist, err := a.History(identityShort(b))
	if err != nil || len(hist) != 1 {
		t.Fatalf("history after a retry: %d messages (%v)", len(hist), err)
	}
}

// Redeeming a fresh invite must not rename a contact or reset when it was added (research V2).
func TestRedeemKeepsName(t *testing.T) {
	t.Parallel()
	a, b := newNode(t), newNode(t)
	befriend(t, a, b)
	if err := a.store.Put(context.Background(), store.Contact{Pub: b.id.PublicKey(), Name: "bob"}); err != nil {
		t.Fatal(err)
	}
	before, _ := a.store.Get(b.id.PublicKey())
	uri, err := a.CreateInvite(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.AddContact(context.Background(), uri, ""); err != nil {
		t.Fatal(err)
	}
	after, _ := a.store.Get(b.id.PublicKey())
	if after.Name != "bob" || after.AddedAt != before.AddedAt {
		t.Fatalf("contact changed on re-redeem: %q added %d (was %q, %d)", after.Name, after.AddedAt, before.Name, before.AddedAt)
	}
	if mine, _ := b.store.Get(a.id.PublicKey()); mine.Name != "alice" {
		t.Fatalf("invitee renamed its contact to %q", mine.Name)
	}
}

func TestTransferAdmission(t *testing.T) {
	t.Parallel()
	n := newNode(t)
	one, two := []byte("contact-one"), []byte("contact-two")
	var releases []func()
	for range maxIncomingPerContact {
		r, ok := n.admitTransfer(one)
		if !ok {
			t.Fatal("slot refused below the per-contact limit")
		}
		releases = append(releases, r)
	}
	if _, ok := n.tryAdmit(one); ok {
		t.Fatal("per-contact limit not enforced")
	}
	if r, ok := n.admitTransfer(two); !ok {
		t.Fatal("another contact was refused")
	} else {
		r()
	}
	releases[0]()
	releases[0]() // release is idempotent
	if r, ok := n.admitTransfer(one); !ok {
		t.Fatal("slot not returned")
	} else {
		r()
	}
	if n.incomingTotal != 1 {
		t.Fatalf("total %d, want 1", n.incomingTotal)
	}
}

func TestStrangerBucket(t *testing.T) {
	t.Parallel()
	b := newBucket(60, 3) // one token per second
	now := time.Unix(1000, 0)
	for i := range 3 {
		if !b.allow(now) {
			t.Fatalf("burst token %d refused", i)
		}
	}
	if b.allow(now) {
		t.Fatal("burst exceeded")
	}
	if !b.allow(now.Add(1100 * time.Millisecond)) {
		t.Fatal("token not refilled")
	}
}

// TestTransferAdmissionWaits: an offer that arrives while both slots are taken gets the first one released (the
// sender's next file often arrives just before the receiver frees the slot of the last one).
func TestTransferAdmissionWaits(t *testing.T) {
	t.Parallel()
	n := newNode(t)
	one := []byte("contact-one")
	r1, _ := n.admitTransfer(one)
	r2, _ := n.admitTransfer(one)
	defer r2()
	go func() { time.Sleep(300 * time.Millisecond); r1() }()
	start := time.Now()
	r3, ok := n.admitTransfer(one)
	if !ok {
		t.Fatal("a waiting offer was refused although a slot freed up")
	}
	r3()
	if d := time.Since(start); d < 250*time.Millisecond || d > slotWait {
		t.Fatalf("waited %v", d)
	}
}
