package desktop

import (
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const tid = "0123456789abcdef"

// fileNode answers file.send (failing for names containing "bad") and file.accept.
type fileNode struct {
	mu   sync.Mutex
	sent []string
	acc  map[string]any
}

func (f *fileNode) Call(method string, params, _ any) error {
	p := params.(map[string]any)
	f.mu.Lock()
	defer f.mu.Unlock()
	switch method {
	case "file.send":
		f.sent = append(f.sent, p["path"].(string))
		if strings.Contains(p["path"].(string), "bad") {
			return errors.New("transfer failed: peer declined the file")
		}
	case "file.accept":
		f.acc = p
	default:
		return errors.New("unexpected " + method)
	}
	return nil
}

type recorder struct {
	mu  sync.Mutex
	evs []Event
	nts []string
}

func (r *recorder) emit(_ string, d any) {
	r.mu.Lock()
	r.evs = append(r.evs, d.(Event))
	r.mu.Unlock()
}
func (r *recorder) notify(t, _ string) { r.mu.Lock(); r.nts = append(r.nts, t); r.mu.Unlock() }

func TestSendFiles(t *testing.T) {
	f, r := &fileNode{}, &recorder{}
	s := &Service{API: f, Emit: r.emit}
	home := t.TempDir() // an absolute path on every OS
	if err := s.SendFiles(alice, []string{filepath.Join(home, "ok.txt"), filepath.Join(home, "bad\x1b.txt")}); err != nil {
		t.Fatal(err)
	}
	s.Wait()
	if len(f.sent) != 2 {
		t.Fatalf("sent %v", f.sent)
	}
	if len(r.evs) != 1 || r.evs[0].Type != "file.error" || r.evs[0].Name != "bad\uFFFD.txt" || !strings.Contains(r.evs[0].Error, "declined") {
		t.Fatalf("events %+v", r.evs)
	}
	for _, tc := range []struct {
		short string
		paths []string
		want  string
	}{
		{"x", []string{"/a"}, "contact"},
		{alice, []string{"relative.txt"}, "unexpected file location"},
		{alice, make([]string, MaxFilesPerSend+1), "at most 20"},
	} {
		if err := s.SendFiles(tc.short, tc.paths); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("SendFiles(%q, %d paths) = %v, want %q", tc.short, len(tc.paths), err, tc.want)
		}
	}
}

func TestAcceptAndShowDownload(t *testing.T) {
	f, r := &fileNode{}, &recorder{}
	var opened string
	s := &Service{API: f, Emit: r.emit, OpenFolder: func(p string) error { opened = p; return nil }}
	if err := s.AcceptFile(tid, true); err != nil || f.acc["transfer"] != tid || f.acc["accept"] != true {
		t.Fatalf("accept %v %v", f.acc, err)
	}
	if err := s.AcceptFile("../x", true); err == nil {
		t.Fatal("bad transfer ID accepted")
	}
	if err := s.ShowDownload(tid); err == nil {
		t.Fatal("unknown download opened")
	}
	s.Forward(&fakeEvents{evs: []map[string]any{
		{"type": "file.done", "transfer": tid, "direction": "in", "contact": alice, "name": "a.pdf", "size": 3.0, "path": "/dl/a.pdf"},
	}})
	if len(r.evs) != 2 || !r.evs[0].Saved || r.evs[0].Size != 3 {
		t.Fatalf("events %+v", r.evs)
	}
	if err := s.ShowDownload(tid); err != nil || opened != "/dl/a.pdf" {
		t.Fatalf("show %q %v", opened, err)
	}
}

func TestFileEventsAndNotifications(t *testing.T) {
	r := &recorder{}
	focused := false
	s := &Service{Emit: r.emit, Notify: r.notify, Focused: func() bool { return focused }}
	s.Forward(&fakeEvents{evs: []map[string]any{
		{"type": "file.offer", "transfer": tid, "contact": alice, "name": "big\u202e.iso", "size": 3e7, "from": "Bob"},
		{"type": "file.started", "transfer": tid, "direction": "out", "contact": alice, "name": "x", "size": 10.0},
		{"type": "file.progress", "transfer": tid, "direction": "out", "done": 5.0, "total": 10.0},
		{"type": "file.progress", "transfer": "nope", "done": 5.0, "total": 10.0}, // dropped
		{"type": "chat.message", "name": "Bob", "message": map[string]any{"id": "m", "contact": alice, "text": "secret"}},
	}})
	if len(r.evs) != 5 { // 4 kept + node.stopped
		t.Fatalf("events %+v", r.evs)
	}
	if o := r.evs[0]; o.Direction != "in" || o.Name != "big.iso" || o.From != "Bob" || o.Size != 30_000_000 {
		t.Errorf("offer %+v", o)
	}
	if p := r.evs[2]; p.Done != 5 || p.Total != 10 {
		t.Errorf("progress %+v", p)
	}
	want := []string{"Bob wants to send you a file", "New message from Bob"}
	if strings.Join(r.nts, "|") != strings.Join(want, "|") {
		t.Errorf("notifications %q, want %q", r.nts, want)
	}
	for _, n := range r.nts {
		if strings.Contains(n, "secret") {
			t.Error("a notification showed the message text")
		}
	}
	focused, r.nts = true, nil
	s.Forward(&fakeEvents{evs: []map[string]any{
		{"type": "chat.message", "name": "Bob", "message": map[string]any{"id": "m2", "contact": alice, "text": "hi"}},
	}})
	if len(r.nts) != 0 {
		t.Errorf("notified while focused: %q", r.nts)
	}
}
