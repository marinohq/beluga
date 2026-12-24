package tui

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/marinohq/beluga/beluga-go/internal/client"
)

// fakeNode answers the local API from memory, like a node with two contacts.
type fakeNode struct {
	mu       sync.Mutex
	sent     []string
	added    []string
	removed  []string
	files    []string
	accepted []bool
	read     []string
	verified bool
}

func (f *fakeNode) Call(method string, params, out any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	var res any
	switch method {
	case "node.info":
		res = map[string]any{"name": "Sam"}
	case "contact.list":
		res = map[string]any{"contacts": []Contact{
			{NodeID: "aa", Short: "aaaa1111", Name: "alice", Verified: true},
			{NodeID: "bb", Short: "bbbb2222", Name: "bob\x1b[31m"},
		}}
	case "chat.history":
		p := params.(map[string]any)
		var msgs []Message
		if p["contact"] == "aaaa1111" {
			msgs = []Message{{ID: "m1", Contact: "aaaa1111", Text: "hi Sam", SentAtMS: 1_700_000_000_000, State: "received"}}
		}
		res = map[string]any{"messages": msgs}
	case "contact.safety":
		res = map[string]any{"safety_number": "11111 22222 33333 44444 55555 66666 77777 88888 99999 00000 12345 67890"}
	case "contact.verify":
		p := params.(map[string]any)
		f.verified = p["verified"] == true
		res = Contact{Short: fmt.Sprint(p["contact"]), Name: "alice", Verified: f.verified}
	case "contact.remove":
		f.removed = append(f.removed, fmt.Sprint(params.(map[string]any)["contact"]))
		res = map[string]any{"name": "alice", "removed": true}
	case "file.send":
		p := params.(map[string]any)
		f.files = append(f.files, fmt.Sprint(p["path"]))
		if p["clean"] != true { // the terminal never sends a photo with its location
			return errors.New("sent with its hidden details")
		}
		res = map[string]any{"name": "x"}
	case "file.accept":
		f.accepted = append(f.accepted, params.(map[string]any)["accept"] == true)
	case "invite.create":
		res = map[string]any{"uri": "beluga://invite/TESTLINK"}
	case "contact.add":
		f.added = append(f.added, fmt.Sprint(params.(map[string]any)["uri"]))
		res = Contact{Short: "cccc3333", Name: "carol"}
	case "chat.read":
		f.read = append(f.read, fmt.Sprint(params.(map[string]any)["contact"]))
	case "chat.send":
		p := params.(map[string]any)
		f.sent = append(f.sent, fmt.Sprint(p["text"]))
		res = Message{ID: fmt.Sprintf("s%d", len(f.sent)), Contact: fmt.Sprint(p["contact"]), Outgoing: true,
			Text: fmt.Sprint(p["text"]), SentAtMS: time.Now().UnixMilli(), State: "pending"}
	default:
		return fmt.Errorf("unexpected method %s", method)
	}
	if out == nil {
		return nil
	}
	b, _ := json.Marshal(res)
	return json.Unmarshal(b, out)
}

// drive runs a command and feeds every resulting message back into the model, like the Bubble Tea runtime.
func drive(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	queue := []tea.Cmd{cmd}
	for len(queue) > 0 {
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		msg := c()
		if b, ok := msg.(tea.BatchMsg); ok {
			queue = append(queue, b...)
			continue
		}
		if msg == nil || strings.HasPrefix(fmt.Sprintf("%T", msg), "cursor.") {
			continue // the composer's cursor blink would loop forever
		}
		next, more := m.Update(msg)
		m = next.(Model)
		queue = append(queue, more)
	}
	return m
}

func TestModelLoadsSendsAndCountsUnread(t *testing.T) {
	t.Parallel()
	f := &fakeNode{}
	m := New(f, nil, Options{Theme: builtin[len(builtin)-1]}) // mono
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = next.(Model)
	m = drive(t, m, tea.Batch(loadInfo(f), loadContacts(f)))
	if m.self != "Sam" || len(m.contacts) != 2 || len(m.hist["aaaa1111"]) != 1 || m.focus != focusComposer {
		t.Fatalf("after load: self=%q contacts=%d hist=%d focus=%v", m.self, len(m.contacts), len(m.hist["aaaa1111"]), m.focus)
	}
	m.ta.SetValue("hello alice")
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = drive(t, next.(Model), cmd)
	if len(f.sent) != 1 || f.sent[0] != "hello alice" || m.ta.Value() != "" {
		t.Fatalf("send: %v, composer %q", f.sent, m.ta.Value())
	}
	last := m.hist["aaaa1111"][len(m.hist["aaaa1111"])-1]
	if last.State != "pending" || !strings.Contains(m.vp.View(), "(waiting)") {
		t.Fatalf("pending not shown: %+v", last)
	}
	// The node delivers it: chat.state replaces the message in place.
	m.event(eventMsg{"type": "chat.state", "message": map[string]any{"id": last.ID, "contact": "aaaa1111", "outgoing": true, "text": "hello alice", "state": "delivered"}})
	if got := m.hist["aaaa1111"]; len(got) != 2 || got[1].State != "delivered" || strings.Contains(m.vp.View(), "(waiting)") {
		t.Fatalf("state change: %+v", got)
	}
	// A message for bob while alice is open counts as unread for bob.
	m.event(eventMsg{"type": "chat.message", "message": map[string]any{"id": "x1", "contact": "bbbb2222", "text": "yo", "state": "received"}})
	if m.unread["bbbb2222"] != 1 {
		t.Fatalf("unread: %v", m.unread)
	}
	// Another app of the same node read it, and deleted a message here.
	m.event(eventMsg{"type": "chat.read", "contact": "bbbb2222", "unread": 0.0})
	if m.unread["bbbb2222"] != 0 {
		t.Fatalf("unread after chat.read: %v", m.unread)
	}
	m.event(eventMsg{"type": "chat.deleted", "contact": "aaaa1111", "id": last.ID, "unread": 0.0})
	if len(m.hist["aaaa1111"]) != 1 || strings.Contains(m.vp.View(), "hello alice") {
		t.Fatal("a deleted message is still shown")
	}
	if !slices.Contains(f.read, "aaaa1111") {
		t.Fatalf("the node wasn't told what was read: %v", f.read)
	}
	m.event(eventMsg{"type": "chat.message", "message": map[string]any{"id": "x2", "contact": "bbbb2222", "text": "yo", "state": "received"}})
	if !strings.Contains(m.View().Content, "1 new") {
		t.Fatal("unread badge not drawn")
	}
	if strings.Contains(m.View().Content, "\x1b[31m") {
		t.Fatal("a contact's escape sequence reached the screen")
	}
}

// An incoming file is announced once (the file notice) and never as a message without words.
func TestFileItemNotification(t *testing.T) {
	t.Parallel()
	for _, withText := range []bool{false, true} {
		m := New(&fakeNode{}, nil, Options{Theme: builtin[len(builtin)-1]})
		m.notifyMode, m.background, m.notifyText = "desktop", true, withText
		title, body := m.noticeFor(Message{Contact: "bbbb2222", File: &client.File{Name: "pic\x1b.png", Size: 2048}}, "bob")
		if title != "bob sent a file" || (body != "") != withText || strings.Contains(body, "\x1b") {
			t.Fatalf("notification %q %q", title, body)
		}
		m.newMessage(Message{Contact: "bbbb2222", File: &client.File{Name: "pic.png"}}, eventMsg{"name": "bob"})
		if len(m.toasts) != 0 {
			t.Fatalf("toast next to the file notice: %+v", m.toasts)
		}
		if title, body := m.noticeFor(Message{Text: "psst"}, "bob"); title != "New message from bob" || (body == "psst") != withText {
			t.Fatalf("notification %q %q", title, body)
		}
	}
}

func TestTUIEndToEnd(t *testing.T) {
	t.Parallel()
	f := &fakeNode{}
	tm := teatest.NewTestModel(t, New(f, nil, Options{Theme: builtin[len(builtin)-1]}), teatest.WithInitialTermSize(100, 30))
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte("hi Sam")) },
		teatest.WithDuration(5*time.Second))
	tm.Type("see you at 8")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte("see you at 8")) },
		teatest.WithDuration(5*time.Second))
	tm.Send(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	fm := tm.FinalModel(t, teatest.WithFinalTimeout(5*time.Second)).(Model)
	if len(f.sent) != 1 || f.sent[0] != "see you at 8" || len(fm.hist["aaaa1111"]) != 2 {
		t.Fatalf("sent %v, history %d", f.sent, len(fm.hist["aaaa1111"]))
	}
}
