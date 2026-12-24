package desktop

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/client"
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
		// By the file's name only: a cleaned copy lies under a random hex folder, which can spell "bad".
		if strings.Contains(filepath.Base(p["path"].(string)), "bad") {
			return errors.New("transfer failed: peer declined the file")
		}
	case "file.accept":
		f.acc = p
	case "contact.remove":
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
func (r *recorder) notify(_, t, _ string) { r.mu.Lock(); r.nts = append(r.nts, t); r.mu.Unlock() }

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

// A contact who writes a lot has one notification, not one per message, and it changes at most every noteEvery.
func TestOneNotificationPerContact(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		var got []string
		s := &Service{API: &fileNode{}, Notify: func(id, title, _ string) {
			mu.Lock()
			defer mu.Unlock()
			got = append(got, id+": "+title)
		}}
		say := func(contact, name string, n int) {
			for range n {
				s.notify(Event{Type: "chat.message", Name: name, Message: &client.Message{Contact: contact}})
			}
		}
		check := func(want ...string) {
			t.Helper()
			synctest.Wait()
			mu.Lock()
			defer mu.Unlock()
			if strings.Join(got, "|") != strings.Join(want, "|") {
				t.Fatalf("got %q, want %q", got, want)
			}
			got = nil
		}
		bob, b := "chat-"+alice, strings.Repeat("b", len(alice))
		say(alice, "Bob", 1000)
		say(b, "Carol", 1)
		check(bob+": New message from Bob", "chat-"+b+": New message from Carol")
		time.Sleep(noteEvery)
		check(bob + ": 1000 new messages from Bob")
		time.Sleep(time.Hour)
		check()
		// Reading starts again, and takes back a change that was about to be shown.
		say(alice, "Bob", 2)
		_ = s.MarkRead(alice) // the fake node doesn't know chat.read
		check(bob + ": 1001 new messages from Bob")
		time.Sleep(noteEvery)
		check()
		say(alice, "Bob", 1)
		check(bob + ": New message from Bob")
		s.notify(Event{Type: "chat.message", Message: &client.Message{Contact: b, File: &client.File{}}})
		check("chat-" + b + ": 2 new messages from a contact")
	})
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

// A click on any notification the app shows leads to the conversation it is about, and nothing else does.
func TestClickedNotificationOpensItsConversation(t *testing.T) {
	r := &recorder{}
	var ids []string
	s := &Service{Emit: r.emit, Notify: func(id, _, _ string) { ids = append(ids, id) }}
	s.Forward(&fakeEvents{evs: []map[string]any{
		{"type": "file.offer", "transfer": tid, "contact": alice, "name": "a.iso", "size": 3e7, "from": "Bob"},
		{"type": "chat.message", "name": "Bob", "message": map[string]any{"id": "m", "contact": alice, "text": "hi"}},
	}})
	if len(ids) != 2 {
		t.Fatalf("notifications %q", ids)
	}
	for _, id := range ids {
		r.evs = nil
		s.OpenNote(id)
		if len(r.evs) != 1 || r.evs[0].Type != NoteOpened || r.evs[0].Short != alice {
			t.Errorf("%s: events %+v", id, r.evs)
		}
	}
	r.evs = nil
	for _, id := range []string{"", "chat-", "chat-../x", "chat-" + alice + "0", "offer-" + tid, "other-" + alice, "chat-" + alice + "\n"} {
		s.OpenNote(id)
	}
	if len(r.evs) != 0 {
		t.Errorf("opened %+v", r.evs)
	}
}

// A photo goes out as a copy without its location (package scrub), under its own name, in SentDir/<contact>/; a
// damaged one isn't sent; removing the contact removes the copies.
func TestSendFilesCleansPhotos(t *testing.T) {
	f, r := &fileNode{}, &recorder{}
	sent := t.TempDir()
	s := &Service{API: f, Emit: r.emit, SentDir: sent}
	home := t.TempDir()
	var enc bytes.Buffer
	if err := jpeg.Encode(&enc, image.NewGray(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	gps := []byte("\xFF\xE1\x00\x1BExif\x00\x00GPS 52.5200 N 13.40")
	photo := append(append(append([]byte{}, enc.Bytes()[:2]...), gps...), enc.Bytes()[2:]...)
	orig := filepath.Join(home, "Holiday.JPG")
	if err := os.WriteFile(orig, photo, 0o600); err != nil {
		t.Fatal(err)
	}
	broken := filepath.Join(home, "broken.jpg")
	if err := os.WriteFile(broken, []byte("\xFF\xD8\xFF\xE1\x00\x40Exif"), 0o600); err != nil {
		t.Fatal(err)
	}
	notes := filepath.Join(home, "notes.txt")
	if err := os.WriteFile(notes, []byte("GPS 52.52"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.SendFiles(alice, []string{orig, broken, notes}); err != nil {
		t.Fatal(err)
	}
	s.Wait()
	slices.Sort(f.sent)
	if len(f.sent) != 2 || f.sent[1] != notes {
		t.Fatalf("sent %v", f.sent)
	}
	copyPath := f.sent[0]
	if filepath.Base(copyPath) != "Holiday.JPG" || !strings.HasPrefix(copyPath, filepath.Join(sent, alice)+string(filepath.Separator)) {
		t.Fatalf("copy at %s", copyPath)
	}
	got, err := os.ReadFile(copyPath) //nolint:gosec // the test's own file
	if err != nil || bytes.Contains(got, []byte("52.52")) {
		t.Fatalf("location still in the copy (%v)", err)
	}
	if b, _ := os.ReadFile(orig); !bytes.Equal(b, photo) { //nolint:gosec // the test's own file
		t.Fatal("the original changed")
	}
	if len(r.evs) != 1 || r.evs[0].Name != "broken.jpg" || !strings.Contains(r.evs[0].Error, "damaged") {
		t.Fatalf("events %+v", r.evs)
	}
	if err := s.RemoveContact(alice); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(sent, alice)); !os.IsNotExist(err) {
		t.Fatal("copies kept after the contact was removed")
	}
}
