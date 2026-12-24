package store

import "testing"

// A contact that redeems another invite keeps its place in the conversation log: a clock that starts again would make
// the user's next edits older than the ones before.
func TestPutKeepsTheLogClock(t *testing.T) {
	t.Parallel()
	s := open(t, t.TempDir(), key(t))
	if err := s.Put(ctx, Contact{Pub: pub(1), Name: "Bob"}); err != nil {
		t.Fatal(err)
	}
	var last uint64
	for range 5 {
		l, err := s.Tick(ctx, pub(1))
		if err != nil {
			t.Fatal(err)
		}
		last = l
	}
	if err := s.Put(ctx, Contact{Pub: pub(1), Hints: []string{"10.0.0.1:7400"}}); err != nil {
		t.Fatal(err)
	}
	if l, err := s.Tick(ctx, pub(1)); err != nil || l <= last {
		t.Fatalf("clock went from %d to %d (%v)", last, l, err)
	}
}
