package store

import (
	"context"
	"math"
	"testing"
)

// QA MF3: what an earlier version stored is bounded when it is read, in every way to read it.
func TestStoredTimeIsBounded(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _, _, pub := conv(t)
	for i, at := range []uint64{1, 9e15, 1 << 63, math.MaxUint64} {
		m := Message{ID: mid(i), Contact: pub, Text: "needle", SentAtMS: at, State: StateReceived}
		if ok, err := s.AddContactMessage(ctx, m); err != nil || !ok {
			t.Fatal(err)
		}
	}
	h, err := s.History(ctx, pub, 10)
	if err != nil || len(h) != 4 {
		t.Fatalf("%v %v", h, err)
	}
	for i, m := range h {
		if want := []uint64{1, MaxSentAtMS, MaxSentAtMS, MaxSentAtMS}[i]; m.SentAtMS != want {
			t.Errorf("%d: %d", i, m.SentAtMS)
		}
	}
	if m, err := s.GetMessage(ctx, pub, mid(2)); err != nil || m.SentAtMS != MaxSentAtMS {
		t.Fatalf("%+v %v", m, err)
	}
	found, _, err := s.Search(ctx, pub, "needle", 10, nil)
	if err != nil || len(found) != 4 {
		t.Fatalf("%v %v", found, err)
	}
	for _, m := range found {
		if m.SentAtMS > MaxSentAtMS {
			t.Errorf("found with %d", m.SentAtMS)
		}
	}
}
