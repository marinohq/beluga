//go:build integration

package integration

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/marinohq/beluga/beluga-go/internal/api"
	"github.com/marinohq/beluga/beluga-go/internal/node"
	"github.com/marinohq/beluga/beluga-go/internal/tui"
)

// serve starts a node with its local API socket in a short temp dir (Unix socket paths are limited to ~104 bytes).
func serve(t *testing.T) (*node.Node, string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "btui")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	n, err := node.New(node.Config{DataDir: dir, Listen: loopback})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	sock := filepath.Join(dir, "api.sock")
	srv, err := api.Listen(ctx, api.Adapt(n), sock)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve(ctx) }()
	t.Cleanup(func() { cancel(); _ = n.Close() })
	return n, sock
}

// TestTUIAgainstRealNodes drives the TUI over a real API socket: it sends to a contact, and a reply arrives live
// through the event stream.
func TestTUIAgainstRealNodes(t *testing.T) {
	ctx := context.Background()
	me, sock := serve(t)
	friend, _ := serve(t)
	uri, err := friend.CreateInvite(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := me.AddContact(ctx, uri, "Marlowe"); err != nil {
		t.Fatal(err)
	}
	calls, events, closeAll, err := tui.Connect(sock)
	if err != nil {
		t.Fatal(err)
	}
	defer closeAll()
	theme, _, _ := tui.LookupTheme("mono", "")
	tm := teatest.NewTestModel(t, tui.New(calls, events, tui.Options{Theme: theme}), teatest.WithInitialTermSize(100, 30))
	wait := func(s string) {
		t.Helper()
		teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte(s)) },
			teatest.WithDuration(10*time.Second))
	}
	wait("Marlowe") // not "friend": the empty-state hint says "a friend", so that matched before the contact loaded
	tm.Type("hello from the tui")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	wait("hello from the tui")
	deadline := time.Now().Add(10 * time.Second)
	for {
		h, _ := friend.History(me.Info()["short"].(string))
		if len(h) == 1 && h[0].Text == "hello from the tui" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("friend never got the message: %v", h)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if _, err := friend.SendChat(ctx, me.Info()["short"].(string), "got it, thanks"); err != nil {
		t.Fatal(err)
	}
	wait("got it, thanks")
	tm.Send(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	tm.WaitFinished(t, teatest.WithFinalTimeout(5*time.Second))
}

// TestTUIAgainstPythonNode is opt-in: BELUGA_TUI_SOCK names a running Python node's api.sock whose first contact is
// reachable. The TUI must work against either implementation, since both serve spec/local-api.md.
func TestTUIAgainstPythonNode(t *testing.T) {
	sock := os.Getenv("BELUGA_TUI_SOCK")
	if sock == "" {
		t.Skip("set BELUGA_TUI_SOCK to a Python node's api.sock")
	}
	calls, events, closeAll, err := tui.Connect(sock)
	if err != nil {
		t.Fatal(err)
	}
	defer closeAll()
	theme, _, _ := tui.LookupTheme("mono", "")
	tm := teatest.NewTestModel(t, tui.New(calls, events, tui.Options{Theme: theme}), teatest.WithInitialTermSize(100, 30))
	wait := func(s string) {
		t.Helper()
		teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte(s)) },
			teatest.WithDuration(10*time.Second))
	}
	wait("Contacts")
	tm.Type("hello python")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	wait("hello python")
	tm.Send(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	tm.WaitFinished(t, teatest.WithFinalTimeout(5*time.Second))
}
