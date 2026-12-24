package tui

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

// chanEvents feeds events to plain mode; Next blocks until one is sent or the channel closes.
type chanEvents chan map[string]any

func (c chanEvents) Next() (map[string]any, error) {
	e, ok := <-c
	if !ok {
		return nil, errors.New("closed")
	}
	return e, nil
}

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

func TestPlainMode(t *testing.T) {
	t.Parallel()
	f := &fakeNode{}
	ev := make(chanEvents, 4)
	in, inW := io.Pipe()
	out := &syncBuf{}
	done := make(chan error, 1)
	go func() { done <- RunPlain(f, ev, in, out) }()
	waitFor := func(s string) {
		t.Helper()
		deadline := time.Now().Add(time.Minute) // a ceiling, not a delay
		for !strings.Contains(out.String(), s) {
			if time.Now().After(deadline) {
				t.Fatalf("no %q in output:\n%s", s, out.String())
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	say := func(line string) { t.Helper(); _, _ = io.WriteString(inW, line+"\n") }

	waitFor("Messages go to alice")
	say("hello there")
	waitFor("alice is offline. The message will go") // the fake node returns pending
	say("/to bob")
	waitFor("Messages now go to bob")
	say("/remove alice")
	waitFor("type: /remove alice yes")
	say("/verify alice")
	waitFor("11111 22222")
	ev <- map[string]any{"type": "chat.message", "name": "alice", "message": map[string]any{"id": "e1", "contact": "aaaa1111", "text": "hi \x1b[2Jthere"}}
	waitFor("alice: hi �[2Jthere")
	ev <- map[string]any{"type": "contact.presence", "contact": "aaaa1111", "online": true, "route": "tor"}
	ev <- map[string]any{"type": "contact.route", "contact": "aaaa1111", "route": "direct"} // no second "alice is online"
	ev <- map[string]any{"type": "file.offer", "transfer": "t1", "contact": "aaaa1111", "from": "alice", "name": "notes.txt", "size": float64(30 << 20)}
	waitFor("Type /accept 1 or /decline 1")
	say("/accept 1")
	waitFor("Receiving notes.txt")
	say("/remove alice yes")
	waitFor("Removed alice")
	say("/quit")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(out.String(), "alice is online."); n != 1 {
		t.Errorf("said %d times that alice is online, want once", n)
	}
	if len(f.sent) != 1 || f.sent[0] != "hello there" || len(f.accepted) != 1 || len(f.removed) != 1 {
		t.Fatalf("sent %v accepted %v removed %v", f.sent, f.accepted, f.removed)
	}
	if strings.Contains(out.String(), "\x1b") {
		t.Fatal("an escape sequence reached the output")
	}
	close(ev)
}
