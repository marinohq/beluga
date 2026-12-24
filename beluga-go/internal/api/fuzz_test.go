package api

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/node"
	"github.com/marinohq/beluga/beluga-go/internal/update"
)

// FuzzAnswer feeds request lines to the API over a node that does nothing. Every line gets one line back, within
// MaxLine, that is a JSON-RPC answer with a result or an error, and never both.
func FuzzAnswer(f *testing.F) {
	for method, params := range map[string][]string{
		"node.info": {`{}`, `null`, `[]`, `"x"`}, "update.check": {`{}`}, "events.subscribe": {`{}`}, "no.such": {`{}`},
		"invite.create": {`{"ttl_s":60,"max_hints":16}`}, "contact.add": {`{"uri":"beluga://invite/x","name":"Bob"}`},
		"contact.pending": {`{}`}, "contact.verify": {`{"contact":"bob","verified":true}`}, "contact.rename": {`{"contact":"bob","name":"Bob"}`},
		"chat.send": {
			`{"contact":"bob","text":"hi"}`,
			`{"contact":"bob","sticker":{"pack":1,"index":2},"reply_to":"00112233445566778899aabbccddeeff"}`,
		},
		"chat.react": {`{"contact":"bob","id":"01","emoji":"🐋"}`}, "chat.edit": {`{"contact":"bob","id":"01","text":"x"}`},
		"chat.delete": {`{"contact":"bob","id":"01","for":"both"}`}, "chat.history": {`{"contact":"bob","before":"zz","limit":1000}`},
		"chat.search": {`{"query":"x","limit":200}`}, "file.accept": {`{"transfer":"t","accept":true}`},
		"file.send":   {`{"contact":"bob","path":"/x","kind":"voice","duration_ms":18446744073709551615}`},
		"profile.set": {`{"name":"Bob"}`}, "profile.picture": {`{"portrait":"wave-3"}`, `{"portrait":"wave-3","path":"/x"}`},
		"share.set": {`{"path":null}`}, "share.allow": {`{"contact":"bob","allow":true}`},
		"share.list": {`{"contact":"bob","path":"a/b","offset":-1}`}, "nearby.set": {`{"on":true}`},
	} {
		for _, p := range params {
			f.Add([]byte(`{"jsonrpc":"2.0","id":1,"method":"` + method + `","params":` + p + `}`))
		}
	}
	f.Add([]byte(`{"jsonrpc":"2.0","id":{"a":[1,"<\u2028\ud800"]},"method":"node.info"}`))
	f.Add([]byte(`{"jsonrpc":"2.0","id":1,"method":"node.info","params":` + strings.Repeat("[", 20_000)))
	f.Add([]byte("{\"jsonrpc\":\"2.0\",\"method\":\"\xff\"}"))
	f.Add([]byte(`{"JSONRPC":"2.0","Method":"node.info","method":"chat.send"}`))
	s := &Server{n: stub{}}
	f.Fuzz(func(t *testing.T, line []byte) {
		if len(line) > MaxLine || bytes.IndexByte(line, '\n') >= 0 { // the scanner never passes these on
			return
		}
		resp, subscribe := s.answer(context.Background(), line)
		out := encodeResponse(resp)
		if len(out) == 0 || len(out) > MaxLine || bytes.IndexByte(out, '\n') != len(out)-1 {
			t.Fatalf("%d bytes, not one line: %q", len(out), out[:min(len(out), 200)])
		}
		var got map[string]json.RawMessage
		if err := json.Unmarshal(out, &got); err != nil {
			t.Fatalf("%v: %q", err, out)
		}
		_, result := got["result"]
		_, failed := got["error"]
		if string(got["jsonrpc"]) != `"2.0"` || got["id"] == nil || result == failed || (subscribe && failed) {
			t.Fatalf("%q", out)
		}
	})
}

// stub is a Node that does nothing.
type stub struct{}

func (stub) Info() map[string]any {
	return map[string]any{}
}
func (stub) CreateInvite(time.Duration, int) (string, error) {
	return "x", nil
}
func (stub) AddContact(context.Context, string, string) (contact, error) {
	return contact{}, nil
}
func (stub) Adding() []map[string]any {
	return []map[string]any{}
}
func (stub) CancelAdding(string) ([]map[string]any, error) {
	return []map[string]any{}, nil
}
func (stub) Contacts() []map[string]any {
	return []map[string]any{}
}
func (stub) Safety(string) (map[string]any, error) {
	return map[string]any{}, nil
}
func (stub) RemoveContact(context.Context, string) (map[string]any, error) {
	return map[string]any{}, nil
}
func (stub) ExportBackup(context.Context, string) (map[string]any, error) {
	return map[string]any{}, nil
}
func (stub) Protect(context.Context, string) (map[string]any, error) {
	return map[string]any{}, nil
}
func (stub) Verify(context.Context, string, bool) (contact, error) {
	return contact{}, nil
}
func (stub) Rename(context.Context, string, string) (contact, error) {
	return contact{}, nil
}
func (stub) Nearby() map[string]any {
	return map[string]any{}
}
func (stub) SetNearby(context.Context, bool) (map[string]any, error) {
	return map[string]any{}, nil
}
func (stub) SendChat(context.Context, string, string) (map[string]any, error) {
	return map[string]any{}, nil
}
func (stub) Send(context.Context, string, node.Draft) (map[string]any, error) {
	return map[string]any{}, nil
}
func (stub) React(context.Context, string, string, string) (map[string]any, error) {
	return map[string]any{}, nil
}
func (stub) Edit(context.Context, string, string, string) (map[string]any, error) {
	return map[string]any{}, nil
}
func (stub) DeleteForBoth(context.Context, string, string) (map[string]any, error) {
	return map[string]any{}, nil
}
func (stub) Receipts() bool {
	return false
}
func (stub) SetReceipts(context.Context, bool) (map[string]any, error) {
	return map[string]any{}, nil
}
func (stub) History(string, []byte, int) ([]map[string]any, bool, error) {
	return []map[string]any{}, false, nil
}
func (stub) ReadChat(context.Context, string, string) (map[string]any, error) {
	return map[string]any{}, nil
}
func (stub) DeleteMessage(context.Context, string, string) (map[string]any, error) {
	return map[string]any{}, nil
}
func (stub) Search(context.Context, string, string, int) ([]map[string]any, bool, error) {
	return []map[string]any{}, false, nil
}
func (stub) SendFile(context.Context, string, string) (map[string]any, error) {
	return map[string]any{}, nil
}
func (stub) SendFileAs(context.Context, string, string, string, uint64) (map[string]any, error) {
	return map[string]any{}, nil
}
func (stub) SendFileClean(context.Context, string, string, string, uint64) (map[string]any, error) {
	return map[string]any{}, nil
}
func (stub) RetryFile(context.Context, string, string) (map[string]any, error) {
	return map[string]any{}, nil
}
func (stub) AcceptFile(string, bool) (map[string]any, error) {
	return map[string]any{}, nil
}
func (stub) SetName(string) (string, error) {
	return "x", nil
}
func (stub) SetPicture(*string, *string) (map[string]any, error) {
	return map[string]any{}, nil
}
func (stub) Picture(string) (map[string]any, error) {
	return map[string]any{}, nil
}
func (stub) ShareSet(*string) (map[string]any, error) {
	return map[string]any{}, nil
}
func (stub) ShareAllow(string, bool) (map[string]any, error) {
	return map[string]any{}, nil
}
func (stub) ShareStatus() map[string]any {
	return map[string]any{}
}
func (stub) ShareStat(context.Context, string, string) (any, error) {
	return map[string]any{}, nil
}
func (stub) ShareList(context.Context, string, string, uint64) (map[string]any, error) {
	return map[string]any{}, nil
}
func (stub) ShareGet(context.Context, string, string) (map[string]any, error) {
	return map[string]any{}, nil
}
func (stub) Subscribe() (<-chan node.Event, func()) { return nil, func() {} }
func (stub) CheckUpdate(context.Context) (update.Result, error) {
	return update.Result{}, nil
}
