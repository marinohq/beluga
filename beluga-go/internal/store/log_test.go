package store

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"

	"github.com/marinohq/beluga/beluga-go/internal/wire"
)

func TestLamportTickAndObserve(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, dir, key, pub := conv(t)
	for want := uint64(1); want <= 3; want++ {
		if got, err := s.Tick(ctx, pub); err != nil || got != want {
			t.Fatalf("tick: %d %v, want %d", got, err, want)
		}
	}
	if err := s.Observe(ctx, pub, 10); err != nil {
		t.Fatal(err)
	}
	if err := s.Observe(ctx, pub, 4); err != nil { // lower: no change
		t.Fatal(err)
	}
	if got, _ := s.Tick(ctx, pub); got != 11 {
		t.Fatalf("after observing 10: %d", got)
	}
	if err := s.Observe(ctx, pub, wire.MaxLamport); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Tick(ctx, pub); got != wire.MaxLamport {
		t.Fatalf("the counter passed the limit: %d", got)
	}
	_ = s.Close()
	s2, err := Open(ctx, dir, key)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s2.Close() }()
	if c, _ := s2.Get(pub); c.Lamport != wire.MaxLamport {
		t.Fatalf("counter after restart: %d", c.Lamport)
	}
}

func TestApplyRules(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _, _, pub := conv(t)
	add(t, s, pub, 1, true, "mine")
	add(t, s, pub, 2, false, "theirs")
	ev := func(typ uint64, target int, l uint64) Event {
		return Event{ID: fmt.Appendf(nil, "e%015d", l), Contact: pub, Type: typ, Target: mid(target), Lamport: l}
	}

	// The contact may not edit or delete my message; I may not edit theirs.
	if _, out, _ := s.Apply(ctx, ev(wire.TypeEdit, 1, 5), true); out != Refused {
		t.Fatalf("contact edits my message: %v", out)
	}
	if _, out, _ := s.Apply(ctx, ev(wire.TypeDelete, 1, 5), true); out != Refused {
		t.Fatalf("contact deletes my message: %v", out)
	}
	if _, _, err := s.Apply(ctx, ev(wire.TypeEdit, 2, 5), false); !errors.Is(err, ErrRefused) {
		t.Fatalf("I edit their message: %v", err)
	}

	// Edits: the higher Lamport value wins, whatever the order.
	e7 := ev(wire.TypeEdit, 2, 7)
	e7.Text = "seven"
	e6 := ev(wire.TypeEdit, 2, 6)
	e6.Text = "six"
	if m, out, err := s.Apply(ctx, e7, true); err != nil || out != Applied || m.Text != "seven" || !m.Edited {
		t.Fatalf("edit: %+v %v %v", m, out, err)
	}
	if m, out, _ := s.Apply(ctx, e6, true); out != Stale || m.Text != "seven" {
		t.Fatalf("an older edit won: %q %v", m.Text, out)
	}

	// Reactions: one per person, the newer replaces, an empty one removes.
	r := ev(wire.TypeReact, 1, 8)
	r.Emoji = "🐋"
	if m, _, err := s.Apply(ctx, r, true); err != nil || m.Theirs == nil || m.Theirs.Emoji != "🐋" || m.Mine != nil {
		t.Fatalf("their reaction: %+v %v", m, err)
	}
	r.Emoji, r.Lamport = "", 9
	if m, _, _ := s.Apply(ctx, r, true); m.Theirs == nil || m.Theirs.Emoji != "" || m.Theirs.L != 9 {
		t.Fatalf("removed reaction: %+v", m.Theirs)
	}

	// Delete leaves only the mark, and nothing changes a deleted message.
	r2 := ev(wire.TypeReact, 2, 10)
	r2.Emoji = "👍"
	if _, _, err := s.Apply(ctx, r2, false); err != nil {
		t.Fatal(err)
	}
	m, out, err := s.Apply(ctx, ev(wire.TypeDelete, 2, 11), true)
	if err != nil || out != Applied || !m.Deleted || m.Text != "" || m.Mine != nil || m.Edited {
		t.Fatalf("delete: %+v %v %v", m, out, err)
	}
	e12 := ev(wire.TypeEdit, 2, 12)
	e12.Text = "back"
	if m, out, _ := s.Apply(ctx, e12, true); out != Stale || m.Text != "" {
		t.Fatalf("edit after delete: %+v %v", m, out)
	}
	if got, _ := s.GetMessage(ctx, pub, mid(2)); !got.Deleted || got.Text != "" {
		t.Fatalf("stored after delete: %+v", got)
	}
}

func TestOrphansWaitForTheirTarget(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _, _, pub := conv(t)
	e := Event{ID: mid(50), Contact: pub, Type: wire.TypeEdit, Target: mid(3), Text: "fixed", Lamport: 2}
	if _, out, err := s.Apply(ctx, e, true); err != nil || out != Orphan {
		t.Fatalf("early edit: %v %v", out, err)
	}
	if _, _, err := s.Apply(ctx, Event{ID: mid(51), Contact: pub, Type: wire.TypeReact, Target: mid(3), Lamport: 1},
		false); !errors.Is(err, ErrNoMessage) {
		t.Fatalf("my event for a missing message: %v", err)
	}
	add(t, s, pub, 3, false, "fixd")
	got, err := s.TakeOrphans(ctx, pub, mid(3))
	if err != nil || len(got) != 1 || got[0].Text != "fixed" {
		t.Fatalf("orphans: %+v %v", got, err)
	}
	if again, _ := s.TakeOrphans(ctx, pub, mid(3)); len(again) != 0 {
		t.Fatal("orphans handed out twice")
	}

	// Bounded per conversation: the oldest go first.
	for i := range MaxOrphans + 10 {
		o := Event{ID: mid(1000 + i), Contact: pub, Type: wire.TypeReact, Target: mid(5000 + i), Emoji: "x", Lamport: 1}
		if _, _, err := s.Apply(ctx, o, true); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM orphans`).Scan(&n); err != nil || n != MaxOrphans {
		t.Fatalf("orphans kept: %d %v", n, err)
	}
	if first, _ := s.TakeOrphans(ctx, pub, mid(5000)); len(first) != 0 {
		t.Fatal("the oldest orphan was kept")
	}
}

func TestEventsQueueAndReadCoalesces(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _, _, pub := conv(t)
	for i, typ := range []uint64{wire.TypeRead, wire.TypeReact, wire.TypeRead, wire.TypeRead} {
		if err := s.AddEvent(ctx, Event{ID: mid(i), Contact: pub, Type: typ, Target: mid(9), Lamport: uint64(i + 1)}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.PendingEvents(ctx, pub)
	if err != nil || len(got) != 2 || got[0].Type != wire.TypeReact || got[1].Lamport != 4 {
		t.Fatalf("pending events: %+v %v", got, err)
	}
	if err := s.EventDone(ctx, pub, got[0].ID); err != nil {
		t.Fatal(err)
	}
	if all, _ := s.PendingEvents(ctx, nil); len(all) != 1 {
		t.Fatalf("after done: %d", len(all))
	}
	if err := s.Remove(ctx, pub); err != nil {
		t.Fatal(err)
	}
	if all, _ := s.PendingEvents(ctx, nil); len(all) != 0 {
		t.Fatal("a removed contact's events stayed")
	}
}

// Any order of the same events, with duplicates, ends in the same conversation (ADR 0019).
func TestApplyConvergesInAnyOrder(t *testing.T) {
	t.Parallel()
	var events []Event
	var fromContact []bool
	l := uint64(0)
	next := func() uint64 { l++; return l }
	for target := 1; target <= 3; target++ {
		for _, by := range []bool{true, false} {
			for _, emoji := range []string{"a", "", "b"} {
				events = append(events, Event{Type: wire.TypeReact, Target: mid(target), Emoji: emoji, Lamport: next()})
				fromContact = append(fromContact, by)
			}
		}
		events = append(events, Event{Type: wire.TypeEdit, Target: mid(target), Text: "one", Lamport: next()},
			Event{Type: wire.TypeEdit, Target: mid(target), Text: "two", Lamport: next()})
		fromContact = append(fromContact, target != 1, target != 1) // message 1 is mine, 2 and 3 theirs
	}
	events = append(events, Event{Type: wire.TypeDelete, Target: mid(3), Lamport: next()})
	fromContact = append(fromContact, true)

	want := applyShuffled(t, events, fromContact, 0)
	if want[1].Text != "two" || !want[2].Deleted || want[0].Mine == nil || want[0].Mine.Emoji != "b" {
		t.Fatalf("unexpected final state: %+v", want)
	}
	for seed := uint64(1); seed < 20; seed++ {
		if got := applyShuffled(t, events, fromContact, seed); !reflect.DeepEqual(got, want) {
			t.Fatalf("order %d ends differently:\n%+v\n%+v", seed, got, want)
		}
	}
}

// applyShuffled applies events to a fresh conversation of three messages in an order (and with duplicates) chosen
// by seed, and returns the conversation.
func applyShuffled(t *testing.T, events []Event, fromContact []bool, seed uint64) []Message {
	t.Helper()
	ctx := context.Background()
	s, _, _, pub := conv(t)
	add(t, s, pub, 1, true, "m1")
	add(t, s, pub, 2, false, "m2")
	add(t, s, pub, 3, false, "m3")
	order := rand.New(rand.NewPCG(seed, 1)).Perm(len(events)) //nolint:gosec // a reproducible order, not a secret
	order = append(order, order[:len(order)/3]...)            // duplicates
	for i, k := range order {
		e := events[k]
		e.ID, e.Contact = mid(10000+i), pub
		if _, _, err := s.Apply(ctx, e, fromContact[k]); err != nil && !errors.Is(err, ErrRefused) {
			t.Fatal(err)
		}
	}
	ms, err := s.History(ctx, pub, 10)
	if err != nil {
		t.Fatal(err)
	}
	for i := range ms {
		ms[i].Contact = nil // a new contact per run
	}
	return ms
}
