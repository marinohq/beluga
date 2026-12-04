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

// Each version carries only its own messages: CHAT_MSG closes a 0.3.0 stream, the log's types close a 0.2.0 one.
func TestServeLogKeepsVersionsApart(t *testing.T) {
	t.Parallel()
	text := &wire.Text{Text: "hi", Lamport: 1}
	old := &wire.ChatMsg{Text: "hi"}
	for _, tc := range []struct {
		name string
		log  bool
		body wire.Body
		ok   bool
	}{
		{"text on 0.3.0", true, text, true},
		{"read on 0.3.0", true, &wire.Read{Lamport: 4}, true},
		{"chat_msg on 0.2.0", false, old, true},
		{"chat_msg on 0.3.0", true, old, false},
		{"text on 0.2.0", false, text, false},
		{"ping on 0.3.0", true, &wire.Ping{Nonce: 1}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a, b := net.Pipe()
			defer func() { _ = a.Close() }()
			_ = a.SetDeadline(time.Now().Add(5 * time.Second))
			served := make(chan error, 1)
			var got wire.Body
			go func() {
				served <- ServeLog(b, tc.log, func(_ []byte, body wire.Body) error { got = body; return nil }, nil)
				_ = b.Close()
			}()
			err := SendWithID(a, make([]byte, wire.IDLen), tc.body)
			_ = a.Close()
			serr := <-served
			if (err == nil) != tc.ok || (serr == nil) != tc.ok || (got != nil) != tc.ok {
				t.Fatalf("send %v, serve %v, got %v; want ok=%v", err, serr, got, tc.ok)
			}
		})
	}
}
