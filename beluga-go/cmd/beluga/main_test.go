package main

import (
	"testing"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/client"
)

// QA MF3: whatever a contact's clock said, the history can be printed.
func TestClock(t *testing.T) {
	t.Parallel()
	last := time.UnixMilli(client.MaxSentAtMS).Format("15:04:05")
	for in, want := range map[float64]string{
		0: time.UnixMilli(0).Format("15:04:05"), -5: time.UnixMilli(0).Format("15:04:05"), 9e15: last, 1 << 63: last, 1e300: last,
		1763400000000: time.UnixMilli(1763400000000).Format("15:04:05"),
	} {
		if got := clock(in); got != want {
			t.Errorf("%g: %s, want %s", in, got, want)
		}
	}
}
