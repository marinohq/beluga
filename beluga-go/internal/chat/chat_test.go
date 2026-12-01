package chat

import (
	"errors"
	"net"
	"testing"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/wire"
)

// A message the receiver couldn't record is not acknowledged: the sender sees an error and keeps it pending.
func TestNoAckWhenNotRecorded(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		record error
		wantOK bool
	}{
		{"recorded", nil, true},
		{"store failed", errors.New("disk full"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a, b := net.Pipe()
			defer func() { _ = a.Close() }()
			_ = a.SetDeadline(time.Now().Add(5 * time.Second))
			served := make(chan error, 1)
			go func() {
				served <- Serve(b, func([]byte, *wire.ChatMsg) error { return tc.record }, nil)
				_ = b.Close()
			}()
			_, _, err := Send(a, "hello")
			if (err == nil) != tc.wantOK {
				t.Fatalf("send: %v, want ok=%v", err, tc.wantOK)
			}
			_ = a.Close()
			if err := <-served; (err == nil) != tc.wantOK {
				t.Fatalf("serve: %v, want ok=%v", err, tc.wantOK)
			}
		})
	}
}
