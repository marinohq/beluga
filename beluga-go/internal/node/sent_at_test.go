package node

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"math"
	"testing"

	"github.com/marinohq/beluga/beluga-go/internal/chat"
	"github.com/marinohq/beluga/beluga-go/internal/p2p"
	"github.com/marinohq/beluga/beluga-go/internal/store"
	"github.com/marinohq/beluga/beluga-go/internal/wire"
)

// hostileTimes are sent_at_ms values that a contact can send, and what the node makes of them.
var hostileTimes = map[uint64]uint64{
	0: 0, 1763400000000: 1763400000000, store.MaxSentAtMS: store.MaxSentAtMS, store.MaxSentAtMS + 1: store.MaxSentAtMS,
	9e15: store.MaxSentAtMS, 1 << 53: store.MaxSentAtMS, 1 << 63: store.MaxSentAtMS, math.MaxUint64: store.MaxSentAtMS,
}

// QA MF3: a message with an impossible time made its conversation unreadable for good: clients can't decode or show it.
func TestImpossibleTime(t *testing.T) {
	t.Parallel()
	a, b := newNode(t), newNode(t)
	befriend(t, a, b)
	events, stop := a.Subscribe()
	defer stop()
	want := map[string]uint64{}
	for at, w := range hostileTimes {
		s, err := b.open(context.Background(), a.id.PublicKey(), a.Hints(), p2p.ProtoChat)
		if err != nil {
			t.Fatal(err)
		}
		id := make([]byte, 16)
		for i := range 8 {
			id[i] = byte(at >> (8 * i)) //nolint:gosec // the low byte
		}
		id[15] = 1
		if err := chat.SendWithID(s, id, &wire.ChatMsg{Text: "hi", SentAtMS: at}); err != nil {
			t.Fatal(err)
		}
		_ = s.Close()
		want[string(id)] = w
	}
	for range want { // what the apps hear at once, too
		m := waitEvent(t, events, "chat.message")["message"].(map[string]any)
		id, _ := hex.DecodeString(m["id"].(string))
		if m["sent_at_ms"] != want[string(id)] {
			t.Errorf("announced with %v", m["sent_at_ms"])
		}
	}
	h, err := a.History(identityShort(b))
	if err != nil || len(h) != len(want) {
		t.Fatalf("%d %v", len(h), err)
	}
	for _, m := range h {
		if m.SentAtMS != want[string(m.ID)] {
			t.Errorf("%x: %d", m.ID, m.SentAtMS)
		}
		var c struct {
			At int64 `json:"sent_at_ms"`
		}
		if b, _ := json.Marshal(m.Public()); json.Unmarshal(b, &c) != nil || uint64(c.At) != m.SentAtMS { //nolint:gosec // not negative
			t.Errorf("a client reads %d", c.At)
		}
	}
}

func TestShareNumbersAreBounded(t *testing.T) {
	t.Parallel()
	e := entry("x", false, math.MaxUint64, math.MaxUint64)
	if e.Size != 1<<53-1 || e.MTime != store.MaxSentAtMS/1000 {
		t.Fatalf("%+v", e)
	}
	if e := entry("x", false, 5, 1763400000); e.Size != 5 || e.MTime != 1763400000 {
		t.Fatalf("%+v", e)
	}
}
