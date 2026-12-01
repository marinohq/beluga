package desktop

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/marinohq/beluga/beluga-go/internal/client"
)

const alice = "0123456789abcdef"

// fakeNode answers like a node with one contact whose name and messages try to smuggle control characters.
type fakeNode struct {
	mu    sync.Mutex
	calls []string
}

func (f *fakeNode) Call(method string, params, out any) error {
	f.mu.Lock()
	f.calls = append(f.calls, method)
	f.mu.Unlock()
	switch method {
	case "node.info":
		*out.(*Info) = Info{Name: "Me\x1b[2J", Short: "ffffffffffffffff"}
	case "contact.list":
		r := out.(*struct {
			Contacts []client.Contact `json:"contacts"`
		})
		r.Contacts = []client.Contact{{Short: alice, Name: "Al\u202eice", Online: true}}
	case "chat.history":
		b, err := json.Marshal(map[string]any{"messages": []client.Message{{ID: "m1", Contact: alice, Text: "hi\nthere\x07"}}})
		if err != nil {
			return err
		}
		return json.Unmarshal(b, out)
	case "chat.send":
		p := params.(map[string]any)
		*out.(*client.Message) = client.Message{ID: "m2", Contact: p["contact"].(string), Outgoing: true, Text: p["text"].(string), State: "pending"}
	default:
		return errors.New("unexpected " + method)
	}
	return nil
}

func TestCleansContactText(t *testing.T) {
	s := &Service{API: &fakeNode{}}
	info, err := s.Info()
	if err != nil || strings.ContainsRune(info.Name, 0x1b) {
		t.Fatalf("info %q %v", info.Name, err)
	}
	cs, err := s.Contacts()
	if err != nil || len(cs) != 1 || cs[0].Name != "Alice" {
		t.Fatalf("contacts %+v %v", cs, err)
	}
	h, err := s.History(alice)
	if err != nil || h[0].Text != "hi\nthere�" {
		t.Fatalf("history %+v %v", h, err)
	}
}

func TestSendChecksArguments(t *testing.T) {
	f := &fakeNode{}
	s := &Service{API: f}
	for _, tc := range []struct{ short, text, want string }{
		{"alice", "hi", "not a contact ID"},
		{alice + "0", "hi", "not a contact ID"},
		{alice, "   ", "empty"},
		{alice, "\xff", "not valid text"},
		{alice, strings.Repeat("a", MaxText+1), "too long"},
	} {
		if _, err := s.Send(tc.short, tc.text); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("Send(%q, %.10q) = %v, want %q", tc.short, tc.text, err, tc.want)
		}
	}
	if len(f.calls) != 0 {
		t.Fatalf("bad arguments reached the node: %v", f.calls)
	}
	m, err := s.Send(alice, "  hello  ")
	if err != nil || m.Text != "hello" || m.State != "pending" {
		t.Fatalf("send %+v %v", m, err)
	}
	if _, err := s.History("../x"); err == nil {
		t.Fatal("History accepted a bad ID")
	}
}

type fakeEvents struct{ evs []map[string]any }

func (f *fakeEvents) Next() (map[string]any, error) {
	if len(f.evs) == 0 {
		return nil, errors.New("closed")
	}
	e := f.evs[0]
	f.evs = f.evs[1:]
	return e, nil
}

func TestForward(t *testing.T) {
	ev := &fakeEvents{evs: []map[string]any{
		{"type": "chat.message", "name": "Bob\x1b]0;x\x07", "message": map[string]any{"id": "m", "contact": alice, "text": "yo\u202e"}},
		{"type": "contact.presence", "contact": alice, "online": true},
		{"type": "contact.presence", "contact": "not-hex"}, // dropped
		{"type": "contact.added"}, // no contact: dropped
		// What the page files under a contact must name one.
		{"type": "chat.message", "message": map[string]any{"id": "m", "contact": "__proto__", "text": "x"}},
		{"type": "chat.sent", "message": map[string]any{"id": "m", "contact": "", "text": "x"}},
		{"type": "chat.state", "message": map[string]any{"id": "m", "contact": strings.ToUpper(alice), "text": "x"}},
		{"type": "contact.added", "contact": map[string]any{"short": "../x", "name": "X"}},
		{"type": "contact.removed", "contact": map[string]any{"short": "", "name": "X"}},
		{"type": "file.offer", "transfer": strings.Repeat("a", 16), "contact": "nobody", "name": "x"},
		{"type": "file.progress", "transfer": "t", "done": 1, "total": 2}, // G3
		{"type": "contact.added", "contact": map[string]any{"short": alice, "name": "A\tB"}},
	}}
	var got []Event
	s := &Service{Emit: func(name string, data any) {
		if name != EventName {
			t.Errorf("event name %q", name)
		}
		got = append(got, data.(Event))
	}}
	s.Forward(ev)
	if len(got) != 4 {
		t.Fatalf("got %d events: %+v", len(got), got)
	}
	if got[0].Message.Text != "yo" || strings.ContainsAny(got[0].Name, "\x1b\x07") {
		t.Errorf("chat.message not cleaned: %+v", got[0])
	}
	if got[1].Short != alice || !got[1].Online {
		t.Errorf("presence %+v", got[1])
	}
	if got[2].Contact.Name != "A    B" {
		t.Errorf("contact %+v", got[2].Contact)
	}
	if got[3].Type != Stopped {
		t.Errorf("last event %+v", got[3])
	}
}

func TestNamesThatCanBeSeen(t *testing.T) {
	for _, s := range []string{"", " ", "\u0301\u0302", "\u200b\u200d", "\u3164", "\u2800", "\u00ad\u115f", "\u202e", "\ufe0f\u20e3", "\ufffc"} {
		if got := cleanName(s); got != "" {
			t.Errorf("%+q shows as %+q", s, got)
		}
	}
	for _, s := range []string{"Bob", "é", "e\u0301", "\u0301a", "عمر", "नि", "🐳", "👩\u200d💻", "\u3164x", "1", "-", "李"} {
		if got := cleanName(s); got != s {
			t.Errorf("%+q shows as %+q", s, got)
		}
	}
	var told []string
	s := &Service{Notify: func(_, title, _ string) { told = append(told, title) }}
	for _, raw := range []map[string]any{
		{"type": "chat.message", "name": "\u0301", "message": map[string]any{"id": "m", "contact": alice}},
		{"type": "file.offer", "transfer": strings.Repeat("a", 16), "contact": alice, "from": "\u0301", "name": "x"},
	} {
		e, ok := convert(raw)
		if !ok {
			t.Fatalf("%v dropped", raw)
		}
		s.notify(e)
	}
	if len(told) != 2 || told[0] != "New message from a contact" || !strings.HasPrefix(told[1], "A contact ") {
		t.Errorf("notifications %q", told)
	}
}
