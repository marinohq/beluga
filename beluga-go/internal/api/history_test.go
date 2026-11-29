package api

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marinohq/beluga/beluga-go/internal/identity"
	"github.com/marinohq/beluga/beluga-go/internal/node"
	"github.com/marinohq/beluga/beluga-go/internal/store"
)

// fill gives n a contact "bob" and count messages with the given text.
func fill(t *testing.T, n *node.Node, count int, text string) {
	t.Helper()
	other, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := n.Store().Put(ctx, store.Contact{Pub: other.PublicKey(), Name: "bob"}); err != nil {
		t.Fatal(err)
	}
	for i := range count {
		if _, err := n.Store().AddMessage(ctx, store.Message{
			ID: fmt.Appendf(nil, "%016d", i), Contact: other.PublicKey(), Text: text, SentAtMS: uint64(i), State: store.StateReceived, //nolint:gosec // small
		}); err != nil {
			t.Fatal(err)
		}
	}
}

type page struct {
	Messages []struct{ ID, Text string }
	More     bool
}

// QA H1: any conversation can be opened. An answer stays under the line limit, and paging reaches the first message.
func TestHistoryOfAnySizeOpens(t *testing.T) {
	t.Parallel()
	n, sock := start(t)
	const count = 150
	fill(t, n, count, strings.Repeat("<", 16_000))
	c := dial(t, sock)
	seen, before, pages := 0, "", 0
	for {
		p := map[string]any{"contact": "bob"}
		if before != "" {
			p["before"] = before
		}
		var r page
		if err := c.Call("chat.history", p, &r); err != nil {
			t.Fatal(err)
		}
		if len(r.Messages) == 0 {
			t.Fatal("an empty page")
		}
		last, _ := hex.DecodeString(r.Messages[len(r.Messages)-1].ID)
		if want := fmt.Sprintf("%016d", count-1-seen); string(last) != want {
			t.Fatalf("page %d ends at %s, want %s", pages, last, want)
		}
		seen, pages, before = seen+len(r.Messages), pages+1, r.Messages[0].ID
		if !r.More {
			break
		}
	}
	if seen != count || pages < 2 {
		t.Fatalf("%d messages in %d pages", seen, pages)
	}
	var info map[string]any
	if err := c.Call("node.info", nil, &info); err != nil || info["impl"] != "beluga-go" {
		t.Fatalf("the connection after it: %v %v", info, err)
	}
}

func TestHistoryLimitAndBefore(t *testing.T) {
	t.Parallel()
	n, sock := start(t)
	fill(t, n, 5, "x")
	c := dial(t, sock)
	id := func(i int) string { return hex.EncodeToString(fmt.Appendf(nil, "%016d", i)) }
	for _, tc := range []struct {
		params map[string]any
		want   []int
		more   bool
	}{
		{map[string]any{}, []int{0, 1, 2, 3, 4}, false},
		{map[string]any{"limit": 2}, []int{3, 4}, true},
		{map[string]any{"limit": 2, "before": id(3)}, []int{1, 2}, true},
		{map[string]any{"limit": 2, "before": id(2)}, []int{0, 1}, false},
		{map[string]any{"before": id(0)}, nil, false},
	} {
		tc.params["contact"] = "bob"
		var r page
		if err := c.Call("chat.history", tc.params, &r); err != nil {
			t.Fatal(tc.params, err)
		}
		if len(r.Messages) != len(tc.want) || r.More != tc.more {
			t.Fatalf("%v: %v", tc.params, r)
		}
		for i, w := range tc.want {
			if r.Messages[i].ID != id(w) {
				t.Fatalf("%v: %v", tc.params, r)
			}
		}
	}
	for _, bad := range []struct {
		params map[string]any
		code   int
	}{
		{map[string]any{"limit": 0}, CodeInvalidParams},
		{map[string]any{"limit": 1001}, CodeInvalidParams},
		{map[string]any{"before": "zz"}, CodeInvalidParams},
		{map[string]any{"before": id(99)}, CodeNode},
	} {
		bad.params["contact"] = "bob"
		var rpc *Error
		if err := c.Call("chat.history", bad.params, nil); !errors.As(err, &rpc) || rpc.Code != bad.code {
			t.Fatalf("%v: %v", bad.params, err)
		}
	}
}

// A client that gets a line above its limit skips it and stays usable (an older node, or a bug).
func TestClientSkipsOversizeAnswer(t *testing.T) {
	t.Parallel()
	sock := filepath.Join(shortTemp(t), "s")
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		buf := make([]byte, 4096)
		_, _ = conn.Read(buf)
		_, _ = fmt.Fprintf(conn, `{"jsonrpc":"2.0","id":1,"result":{"x":"%s"}}`+"\n", strings.Repeat("y", maxAnswer))
		_, _ = conn.Read(buf)
		_, _ = fmt.Fprintln(conn, `{"jsonrpc":"2.0","id":2,"result":{"impl":"test"}}`)
	}()
	c := dial(t, sock)
	if err := c.Call("big", nil, nil); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("oversize answer: %v", err)
	}
	var info map[string]any
	if err := c.Call("node.info", nil, &info); err != nil || info["impl"] != "test" {
		t.Fatalf("after it: %v %v", info, err)
	}
}

// The server never sends a line above MaxLine, whatever a method returns.
func TestServerReplacesOversizeAnswer(t *testing.T) {
	t.Parallel()
	line := encodeResponse(response{JSONRPC: "2.0", ID: []byte("7"), Result: map[string]any{"x": strings.Repeat("y", MaxLine)}})
	if len(line) > 1000 || !strings.Contains(string(line), `"id":7`) || !strings.Contains(string(line), `"code":1`) {
		t.Fatalf("%d bytes: %.200s", len(line), line)
	}
	if line := encodeResponse(response{JSONRPC: "2.0", ID: []byte("7"), Result: "<&>"}); string(line) != `{"jsonrpc":"2.0","id":7,"result":"<&>"}`+"\n" {
		t.Fatalf("%s", line)
	}
}

func TestReadDeleteSearchOverAPI(t *testing.T) {
	t.Parallel()
	n, sock := start(t)
	fill(t, n, 5, "Grüße")
	c := dial(t, sock)
	id := func(i int) string { return hex.EncodeToString(fmt.Appendf(nil, "%016d", i)) }
	contacts := func() (unread float64) {
		var r struct{ Contacts []map[string]any }
		if err := c.Call("contact.list", nil, &r); err != nil {
			t.Fatal(err)
		}
		return r.Contacts[0]["unread"].(float64)
	}
	if contacts() != 5 {
		t.Fatal("unread")
	}
	var r map[string]any
	if err := c.Call("chat.read", map[string]any{"contact": "bob", "id": id(1)}, &r); err != nil || r["unread"] != 3.0 || contacts() != 3 {
		t.Fatalf("%v %v", r, err)
	}
	if err := c.Call("chat.delete", map[string]any{"contact": "bob", "id": id(4)}, &r); err != nil || r["deleted"] != true || contacts() != 2 {
		t.Fatalf("%v %v", r, err)
	}
	if err := c.Call("chat.read", map[string]any{"contact": "bob"}, &r); err != nil || r["unread"] != 0.0 {
		t.Fatalf("%v %v", r, err)
	}
	var found page
	if err := c.Call("chat.search", map[string]any{"query": "GRÜSSE"}, &found); err != nil || len(found.Messages) != 0 {
		t.Fatalf("%v %v", found, err) // no folding beyond letter case
	}
	if err := c.Call("chat.search", map[string]any{"query": "GRÜßE", "limit": 3}, &found); err != nil || len(found.Messages) != 3 || !found.More || found.Messages[0].ID != id(3) {
		t.Fatalf("%v %v", found, err)
	}
	for _, bad := range []struct {
		method string
		params map[string]any
		code   int
	}{
		{"chat.read", map[string]any{}, CodeInvalidParams},
		{"chat.read", map[string]any{"contact": "bob", "id": "zz"}, CodeNode},
		{"chat.delete", map[string]any{"contact": "bob"}, CodeInvalidParams},
		{"chat.delete", map[string]any{"contact": "bob", "id": id(4)}, CodeNode},
		{"chat.search", map[string]any{}, CodeInvalidParams},
		{"chat.search", map[string]any{"query": strings.Repeat("x", 257)}, CodeInvalidParams},
		{"chat.search", map[string]any{"query": "x", "limit": 201}, CodeInvalidParams},
		{"chat.search", map[string]any{"query": "x", "contact": "nobody"}, CodeNode},
	} {
		var rpc *Error
		if err := c.Call(bad.method, bad.params, nil); !errors.As(err, &rpc) || rpc.Code != bad.code {
			t.Errorf("%s %v: %v", bad.method, bad.params, err)
		}
	}
}

// A search whose hits are long still answers within the line limit.
func TestSearchAnswerIsBounded(t *testing.T) {
	t.Parallel()
	n, sock := start(t)
	fill(t, n, 150, strings.Repeat("\x01", 16_000))
	var found page
	if err := dial(t, sock).Call("chat.search", map[string]any{"query": "\x01", "limit": 200}, &found); err != nil || !found.More || len(found.Messages) == 0 {
		t.Fatalf("%d %v %v", len(found.Messages), found.More, err)
	}
}
