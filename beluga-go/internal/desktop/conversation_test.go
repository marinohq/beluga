package desktop

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/marinohq/beluga/beluga-go/internal/client"
)

// callRecorder answers everything with one hostile message and notes the calls.
type callRecorder struct{ calls []string }

func (r *callRecorder) Call(method string, params, out any) error {
	b, err := json.Marshal(params)
	if err != nil {
		return err
	}
	r.calls = append(r.calls, method+" "+string(b))
	if out == nil {
		return nil
	}
	b, err = json.Marshal(map[string]any{"more": true, "messages": []client.Message{
		{ID: "m1", Contact: alice, Text: "hi\x07", File: &client.File{Name: "a\u202eb", Path: "/home/x/a"}},
	}})
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

func TestConversationCalls(t *testing.T) {
	const id = "0123456789abcdef0123456789abcdef"
	r := &callRecorder{}
	s := &Service{API: r}
	for _, f := range []func() (Page, error){
		func() (Page, error) { return s.HistoryBefore(alice, id) },
		func() (Page, error) { return s.Search("", " hello ") },
		func() (Page, error) { return s.Search(alice, "hello") },
	} {
		p, err := f()
		if err != nil || !p.More || len(p.Messages) != 1 {
			t.Fatalf("%+v %v", p, err)
		}
		if m := p.Messages[0]; m.File.Path != "" || strings.ContainsAny(m.Text+m.File.Name, "\x07\u202e") {
			t.Fatalf("not cleaned: %+v %+v", m, m.File)
		}
	}
	if err := s.MarkRead(alice); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteMessage(alice, id); err != nil {
		t.Fatal(err)
	}
	want := []string{
		`chat.history {"before":"` + id + `","contact":"` + alice + `","limit":200}`,
		`chat.search {"query":"hello"}`,
		`chat.search {"contact":"` + alice + `","query":"hello"}`,
		`chat.read {"contact":"` + alice + `"}`,
		`chat.delete {"contact":"` + alice + `","id":"` + id + `"}`,
	}
	if fmt.Sprint(r.calls) != fmt.Sprint(want) {
		t.Fatalf("%v", r.calls)
	}
	r.calls = nil
	if p, err := s.Search("", "  "); err != nil || p.Messages == nil {
		t.Fatalf("%+v %v", p, err)
	}
	for _, bad := range []error{
		second(s.HistoryBefore("../x", id)), second(s.HistoryBefore(alice, "x")), second(s.Search("x", "q")),
		s.MarkRead("x"), s.DeleteMessage(alice, "../.."), s.DeleteMessage("", id),
	} {
		if bad == nil {
			t.Error("a bad argument was passed on")
		}
	}
	if len(r.calls) != 0 {
		t.Fatalf("%v", r.calls)
	}
}

func second(_ Page, err error) error { return err }

func TestConvertReadAndDeleted(t *testing.T) {
	if e, ok := convert(map[string]any{"type": "chat.read", "contact": alice, "unread": 3.0}); !ok || e.Short != alice || e.Unread != 3 {
		t.Fatalf("%+v %v", e, ok)
	}
	if e, ok := convert(map[string]any{"type": "chat.deleted", "contact": alice, "id": "0123456789abcdef0123456789abcdef", "unread": 1.0}); !ok || e.Short != alice || e.ID == "" || e.Unread != 1 {
		t.Fatalf("%+v %v", e, ok)
	}
	for _, bad := range []map[string]any{{"type": "chat.read", "contact": "x"}, {"type": "chat.deleted", "contact": alice, "id": "<"}} {
		if _, ok := convert(bad); ok {
			t.Errorf("%v accepted", bad)
		}
	}
}
