package api

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/marinohq/beluga/beluga-go/internal/identity"
	"github.com/marinohq/beluga/beluga-go/internal/node"
	"github.com/marinohq/beluga/beluga-go/internal/store"
)

func shortTemp(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("", "bga")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(d) })
	return d
}

func start(t *testing.T) (*node.Node, string) {
	t.Helper()
	dir := shortTemp(t)
	n, err := node.New(node.Config{DataDir: dir, Listen: []string{"/ip4/127.0.0.1/tcp/0"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = n.Close() })
	sock := filepath.Join(dir, "api.sock")
	ctx, cancel := context.WithCancel(context.Background())
	srv, err := Listen(ctx, Adapt(n), sock)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return n, sock
}

func dial(t *testing.T, sock string) *Client {
	t.Helper()
	c, err := Dial(sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func TestRoundTrip(t *testing.T) {
	t.Parallel()
	_, sockA := start(t)
	_, sockB := start(t)
	if fi, err := os.Stat(sockA); err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600) {
		t.Fatalf("socket mode: %v %v", fi, err)
	}
	ca, cb := dial(t, sockA), dial(t, sockB)

	var info map[string]any
	if err := ca.Call("node.info", nil, &info); err != nil || info["impl"] != "beluga-go" {
		t.Fatalf("info: %v %v", info, err)
	}
	var inv struct{ URI, Link string }
	if err := ca.Call("invite.create", map[string]any{"ttl_s": 600}, &inv); err != nil {
		t.Fatal(err)
	}
	var added map[string]any
	if err := cb.Call("contact.add", map[string]any{"uri": inv.Link, "name": "alice"}, &added); err != nil {
		t.Fatal(err)
	}
	if added["name"] != "alice" || added["verified"] != false {
		t.Fatalf("added: %v", added)
	}
	var sa, sb map[string]any
	if err := cb.Call("contact.safety", map[string]any{"contact": "alice"}, &sb); err != nil {
		t.Fatal(err)
	}
	var cs struct{ Contacts []map[string]any }
	if err := ca.Call("contact.list", nil, &cs); err != nil || len(cs.Contacts) != 1 {
		t.Fatalf("list: %v %v", cs, err)
	}
	if err := ca.Call("contact.safety", map[string]any{"contact": cs.Contacts[0]["short"]}, &sa); err != nil {
		t.Fatal(err)
	}
	if sa["safety_number"] != sb["safety_number"] || len(strings.Fields(sb["safety_number"].(string))) != 12 {
		t.Fatalf("safety numbers differ: %v / %v", sa, sb)
	}
	var ver map[string]any
	if err := cb.Call("contact.verify", map[string]any{"contact": "alice", "verified": true}, &ver); err != nil || ver["verified"] != true {
		t.Fatalf("verify: %v %v", ver, err)
	}
	if err := cb.Call("contact.verify", map[string]any{"contact": "alice"}, &ver); err == nil {
		t.Fatal("contact.verify without verified succeeded")
	}

	events := dial(t, sockA)
	if err := events.Subscribe(); err != nil {
		t.Fatal(err)
	}
	var sent map[string]any
	if err := cb.Call("chat.send", map[string]any{"contact": "alice", "text": "via api"}, &sent); err != nil {
		t.Fatal(err)
	}
	for {
		ev, err := events.Next()
		if err != nil {
			t.Fatal(err)
		}
		if ev["type"] == "chat.message" {
			if ev["message"].(map[string]any)["id"] != sent["id"] {
				t.Fatalf("event for another message: %v", ev)
			}
			break
		}
	}
	var hist struct{ Messages []map[string]any }
	if err := cb.Call("chat.history", map[string]any{"contact": "alice"}, &hist); err != nil || len(hist.Messages) != 1 {
		t.Fatalf("history: %v %v", hist, err)
	}

	var renamed map[string]any
	if err := cb.Call("contact.rename", map[string]any{"contact": "alice", "name": "Alice B"}, &renamed); err != nil || renamed["name"] != "Alice B" {
		t.Fatalf("rename: %v %v", renamed, err)
	}
	if err := cb.Call("contact.verify", map[string]any{"contact": "Alice B", "verified": true}, &ver); err != nil {
		t.Fatal("new name is not a reference:", err)
	}
	var near map[string]any
	if err := cb.Call("nearby.get", nil, &near); err != nil || near["on"] != false || near["available"] != false {
		t.Fatalf("nearby.get: %v %v", near, err)
	}

	codes := map[string]int{
		"chat.send": CodeNode, "invite.create": CodeInvalidParams, "no.such": CodeMethodNotFound,
		"nearby.set": CodeNode, "contact.rename": CodeInvalidParams,
	}
	params := map[string]any{
		"chat.send":      map[string]any{"contact": "nobody", "text": "x"},
		"invite.create":  map[string]any{"ttl_s": 1},
		"no.such":        nil,
		"nearby.set":     map[string]any{"on": true},
		"contact.rename": map[string]any{"contact": "Alice B"},
	}
	for m, want := range codes {
		var rpcErr *Error
		if err := cb.Call(m, params[m], nil); !errors.As(err, &rpcErr) || rpcErr.Code != want {
			t.Fatalf("%s: got %v, want code %d", m, err, want)
		}
	}
}

func TestDispatchInProcess(t *testing.T) {
	t.Parallel()
	n, _ := start(t)
	ctx := context.Background()
	res, err := Dispatch(ctx, Adapt(n), "node.info", nil)
	if err != nil || res.(map[string]any)["impl"] != "beluga-go" {
		t.Fatalf("node.info: %v %v", res, err)
	}
	var rpcErr *Error
	if _, err := Dispatch(ctx, Adapt(n), "chat.send", []byte(`{"contact":"nobody","text":"x"}`)); !errors.As(err, &rpcErr) || rpcErr.Code != CodeNode {
		t.Fatalf("chat.send: %v", err)
	}
	if _, err := Dispatch(ctx, Adapt(n), "events.subscribe", nil); !errors.As(err, &rpcErr) || rpcErr.Code != CodeMethodNotFound {
		t.Fatalf("subscribe: %v", err)
	}
}

// A retry of a file that is gone has its own code, so apps needn't read the message.
func TestRetryFileGoneCode(t *testing.T) {
	t.Parallel()
	n, sock := start(t)
	ctx := context.Background()
	other, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	pub := other.PublicKey()
	if err := n.Store().Put(ctx, store.Contact{Pub: pub, Name: "bob"}); err != nil {
		t.Fatal(err)
	}
	id := []byte("gone-gone-gone-g")
	if _, err := n.Store().AddMessage(ctx, store.Message{
		ID: id, Contact: pub, Outgoing: true, State: store.StateFailed, SentAtMS: 1,
		File: &store.File{Name: "a.txt", Size: 1, Path: filepath.Join(t.TempDir(), "a.txt")},
	}); err != nil {
		t.Fatal(err)
	}
	c := dial(t, sock)
	for want, mid := range map[int]string{CodeFileGone: hex.EncodeToString(id), CodeNode: "00"} {
		var rpc *Error
		if err := c.Call("file.retry", map[string]any{"contact": "bob", "id": mid}, nil); !errors.As(err, &rpc) || rpc.Code != want {
			t.Fatalf("want code %d, got %v", want, err)
		}
	}
}

// The conversation log's methods (chat 0.3.0): replies, stickers, reactions, edits, delete for both, receipts.
func TestConversationLogMethods(t *testing.T) {
	t.Parallel()
	_, sockA := start(t)
	_, sockB := start(t)
	ca, cb := dial(t, sockA), dial(t, sockB)
	var inv struct{ URI string }
	if err := ca.Call("invite.create", nil, &inv); err != nil {
		t.Fatal(err)
	}
	if err := cb.Call("contact.add", map[string]any{"uri": inv.URI, "name": "alice"}, nil); err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := cb.Call("chat.send", map[string]any{"contact": "alice", "text": "hi"}, &m); err != nil {
		t.Fatal(err)
	}
	id := m["id"].(string)
	var reply map[string]any
	if err := cb.Call("chat.send", map[string]any{"contact": "alice", "text": "me again", "reply_to": id}, &reply); err != nil ||
		reply["reply_to"] != id {
		t.Fatalf("reply: %v %v", reply, err)
	}
	var st map[string]any
	if err := cb.Call("chat.send", map[string]any{"contact": "alice", "sticker": map[string]any{"pack": 0, "index": 2}}, &st); err != nil ||
		st["sticker"] == nil {
		t.Fatalf("sticker: %v %v", st, err)
	}
	for name, params := range map[string]map[string]any{
		"text and sticker":     {"contact": "alice", "text": "x", "sticker": map[string]any{"pack": 0, "index": 0}},
		"neither":              {"contact": "alice"},
		"sticker without pack": {"contact": "alice", "sticker": map[string]any{"index": 0}},
		"bad reply_to":         {"contact": "alice", "text": "x", "reply_to": "abcd"},
		"unknown reply_to":     {"contact": "alice", "text": "x", "reply_to": strings.Repeat("ab", 16)},
	} {
		if err := cb.Call("chat.send", params, nil); err == nil {
			t.Errorf("chat.send with %s succeeded", name)
		}
	}
	var r map[string]any
	if err := cb.Call("chat.react", map[string]any{"contact": "alice", "id": id, "emoji": "🐋"}, &r); err != nil ||
		r["reactions"].(map[string]any)["mine"] != "🐋" {
		t.Fatalf("react: %v %v", r, err)
	}
	if err := cb.Call("chat.react", map[string]any{"contact": "alice", "id": id}, nil); err == nil {
		t.Error("chat.react without emoji succeeded")
	}
	var e map[string]any
	if err := cb.Call("chat.edit", map[string]any{"contact": "alice", "id": id, "text": "hello"}, &e); err != nil ||
		e["edited"] != true || e["text"] != "hello" {
		t.Fatalf("edit: %v %v", e, err)
	}
	if err := cb.Call("chat.delete", map[string]any{"contact": "alice", "id": id, "for": "everyone"}, nil); err == nil {
		t.Error(`chat.delete for "everyone" succeeded`)
	}
	var d map[string]any
	if err := cb.Call("chat.delete", map[string]any{"contact": "alice", "id": id, "for": "both"}, &d); err != nil ||
		d["deleted"] != true {
		t.Fatalf("delete for both: %v %v", d, err)
	}
	var rc map[string]any
	if err := cb.Call("receipts.get", nil, &rc); err != nil || rc["on"] != false {
		t.Fatalf("receipts are not off by default: %v %v", rc, err)
	}
	if err := cb.Call("receipts.set", map[string]any{"on": true}, &rc); err != nil || rc["on"] != true {
		t.Fatalf("receipts.set: %v %v", rc, err)
	}
	if err := cb.Call("receipts.set", nil, nil); err == nil {
		t.Error("receipts.set without on succeeded")
	}
}

// profile.picture sets a portrait or a picture from a file; node.info and picture.get show it.
func TestProfilePicture(t *testing.T) {
	_, sock := start(t)
	c := dial(t, sock)
	var res map[string]any
	if err := c.Call("profile.picture", map[string]any{"portrait": "swim-2"}, &res); err != nil || res["portrait"] != "swim-2" {
		t.Fatalf("portrait: %v %v", res, err)
	}
	var rpc *Error
	if err := c.Call("profile.picture", map[string]any{}, nil); !errors.As(err, &rpc) || rpc.Code != CodeInvalidParams {
		t.Fatalf("neither portrait nor path: %v", err)
	}
	img := image.NewGray(image.Rect(0, 0, 64, 64))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "me.png")
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := c.Call("profile.picture", map[string]any{"path": path}, &res); err != nil || res["picture"] == "" || res["portrait"] != "" {
		t.Fatalf("picture: %v %v", res, err)
	}
	var info map[string]any
	if err := c.Call("node.info", nil, &info); err != nil || info["picture"] != res["picture"] {
		t.Fatalf("node.info: %v %v", info, err)
	}
	var pic struct {
		Data []byte `json:"data"`
	}
	if err := c.Call("picture.get", map[string]any{"picture": res["picture"]}, &pic); err != nil || len(pic.Data) == 0 {
		t.Fatalf("picture.get: %d bytes, %v", len(pic.Data), err)
	}
	if err := c.Call("picture.get", map[string]any{"picture": "00"}, nil); err == nil {
		t.Fatal("unknown picture returned")
	}
}
