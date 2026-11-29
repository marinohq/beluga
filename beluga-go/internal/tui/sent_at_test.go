package tui

import (
	"testing"

	"github.com/marinohq/beluga/beluga-go/internal/client"
)

// QA MF3: an event's time is another person's clock, and the node may be an older one that doesn't bound it.
func TestEventOfAnyTime(t *testing.T) {
	t.Parallel()
	for in, want := range map[float64]int64{
		1763400000000: 1763400000000, 0: 0, -1: 0, 9e15: client.MaxSentAtMS, 1 << 63: client.MaxSentAtMS, 1e300: client.MaxSentAtMS,
	} {
		if m, ok := decodeMessage(map[string]any{"id": "aa", "sent_at_ms": in}); !ok || m.SentAtMS != want {
			t.Errorf("%g: %+v %v", in, m, ok)
		}
	}
}
