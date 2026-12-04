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

// logRecorder answers like a node for the conversation log, with a hostile reaction and reply ID.
type logRecorder struct{ calls []string }

func (r *logRecorder) Call(method string, params, out any) error {
	b, err := json.Marshal(params)
	if err != nil {
		return err
	}
	r.calls = append(r.calls, method+" "+string(b))
	if out == nil {
		return nil
	}
	if m, ok := out.(*client.Message); ok {
		*m = client.Message{ID: "m1", Contact: alice, Text: "x\x07", ReplyTo: "../../etc", Lamport: -4,
			Reactions: &client.Reactions{Mine: "\u202e", Theirs: "🐋\x1b"}}
		return nil
	}
	return json.Unmarshal([]byte(`{"on":true}`), out)
}

func TestConversationLogCalls(t *testing.T) {
	const id = "0123456789abcdef0123456789abcdef"
	r := &logRecorder{}
	s := &Service{API: r}
	for _, f := range []func() (client.Message, error){
		func() (client.Message, error) { return s.Reply(alice, " yes ", id) },
		func() (client.Message, error) { return s.React(alice, id, "🐋") },
		func() (client.Message, error) { return s.React(alice, id, "") },
		func() (client.Message, error) { return s.Edit(alice, id, "fixed") },
		func() (client.Message, error) { return s.DeleteForBoth(alice, id) },
	} {
		m, err := f()
		if err != nil {
			t.Fatal(err)
		}
		if m.ReplyTo != "" || m.Lamport != 0 || m.Text != "x�" || m.Reactions == nil ||
			m.Reactions.Mine != "" || m.Reactions.Theirs != "🐋�" {
			t.Fatalf("not cleaned: %+v %+v", m, m.Reactions)
		}
	}
	if rc, err := s.Receipts(); err != nil || !rc.On {
		t.Fatalf("%+v %v", rc, err)
	}
	if _, err := s.SetReceipts(true); err != nil {
		t.Fatal(err)
	}
	want := []string{
		`chat.send {"contact":"` + alice + `","reply_to":"` + id + `","text":"yes"}`,
		`chat.react {"contact":"` + alice + `","emoji":"🐋","id":"` + id + `"}`,
		`chat.react {"contact":"` + alice + `","emoji":"","id":"` + id + `"}`,
		`chat.edit {"contact":"` + alice + `","id":"` + id + `","text":"fixed"}`,
		`chat.delete {"contact":"` + alice + `","for":"both","id":"` + id + `"}`,
		`receipts.get null`,
		`receipts.set {"on":true}`,
	}
	if fmt.Sprint(r.calls) != fmt.Sprint(want) {
		t.Fatalf("%v", r.calls)
	}
	r.calls = nil
	bad := []func() (client.Message, error){
		func() (client.Message, error) { return s.Reply(alice, "hi", "x") },
		func() (client.Message, error) { return s.Reply(alice, " ", id) },
		func() (client.Message, error) { return s.React(alice, id, strings.Repeat("a", MaxEmoji+1)) },
		func() (client.Message, error) { return s.React(alice, id, "\u202e") },
		func() (client.Message, error) { return s.React("x", id, "a") },
		func() (client.Message, error) { return s.Edit(alice, id, "") },
		func() (client.Message, error) { return s.Edit(alice, "../", "a") },
		func() (client.Message, error) { return s.DeleteForBoth(alice, "") },
	}
	for i, f := range bad {
		if _, err := f(); err == nil {
			t.Errorf("bad call %d was passed on", i)
		}
	}
	if len(r.calls) != 0 {
		t.Fatalf("%v", r.calls)
	}
}

func TestConvertConversationLog(t *testing.T) {
	e, ok := convert(map[string]any{"type": "chat.updated", "message": map[string]any{"id": "m", "contact": alice, "edited": true}})
	if !ok || e.Message == nil || !e.Message.Edited {
		t.Fatalf("%+v %v", e, ok)
	}
	if e, ok := convert(map[string]any{"type": "chat.read_by", "contact": alice, "lamport": 7.0}); !ok || e.Lamport != 7 {
		t.Fatalf("%+v %v", e, ok)
	}
	if e, ok := convert(map[string]any{"type": "chat.too_old", "contact": alice, "event": "react"}); !ok || e.Kind != "react" {
		t.Fatalf("%+v %v", e, ok)
	}
	for _, bad := range []map[string]any{
		{"type": "chat.read_by", "contact": "x", "lamport": 1.0},
		{"type": "chat.too_old", "contact": alice, "event": "<b>"},
		{"type": "chat.updated", "message": map[string]any{"id": "m", "contact": "x"}},
	} {
		if _, ok := convert(bad); ok {
			t.Errorf("%v accepted", bad)
		}
	}
	if e, _ := convert(map[string]any{"type": "chat.read_by", "contact": alice, "lamport": -3.0}); e.Lamport != 0 {
		t.Fatalf("negative lamport kept: %d", e.Lamport)
	}
}
