package client

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/config"
)

// fake has no CallLong, so LongCall must fall back to Call.
type fake struct{ calls []string }

func (f *fake) Call(method string, _, _ any) error { f.calls = append(f.calls, method); return nil }

func TestLongCallFallsBack(t *testing.T) {
	f := &fake{}
	if err := LongCall(f, "file.send", nil, nil); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 1 || f.calls[0] != "file.send" {
		t.Fatalf("calls = %v", f.calls)
	}
}

func TestTailBufferKeepsEnd(t *testing.T) {
	b := &tailBuffer{max: 8}
	_, _ = b.Write([]byte("0123456789"))
	_, _ = b.Write([]byte("ab"))
	if got := b.String(); got != "456789ab" {
		t.Fatalf("got %q", got)
	}
}

// shortDir keeps the socket path under the 104-byte limit (t.TempDir is long on some systems).
func shortDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("", "blc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(d) })
	return d
}

func TestAliveIgnoresStaleSocket(t *testing.T) {
	sock := config.SocketPath(shortDir(t))
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	if l, ok := ln.(*net.UnixListener); ok {
		l.SetUnlinkOnClose(false)
	}
	_ = ln.Close() // the file stays, nobody listens: a crashed node
	if Alive(sock) {
		t.Fatal("stale socket reported alive")
	}
}

func TestEnsureNodeReportsFailedStart(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake belugad is a shell script")
	}
	dir := shortDir(t)
	bin := filepath.Join(dir, "belugad")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho 'bad passphrase' >&2\nexit 1\n"), 0o700); err != nil { //nolint:gosec // test script
		t.Fatal(err)
	}
	_, err := EnsureNode(context.Background(), NodeOptions{DataDir: dir, Belugad: bin, Wait: 5 * time.Second})
	if err == nil || !strings.Contains(err.Error(), "bad passphrase") {
		t.Fatalf("err = %v", err)
	}
}

// TestEnsureNodeStartsAndAttaches builds belugad, starts it as a child, attaches a second time, chats with the
// event stream open and stops the child.
func TestEnsureNodeStartsAndAttaches(t *testing.T) {
	if testing.Short() {
		t.Skip("builds belugad")
	}
	dir := shortDir(t)
	bin := filepath.Join(dir, belugadName)
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", bin, "../../cmd/belugad").CombinedOutput(); err != nil { //nolint:gosec // test build
		t.Fatalf("build: %v\n%s", err, out)
	}
	data := filepath.Join(dir, "d")
	t.Setenv("BELUGA_PASSPHRASE", "test passphrase for client")
	opt := NodeOptions{DataDir: data, Belugad: bin, Args: []string{"--listen", "/ip4/127.0.0.1/tcp/0", "--lan=false", "--dht=false", "--upnp=false"}}
	n, err := EnsureNode(context.Background(), opt)
	if err != nil {
		t.Fatal(err)
	}
	defer n.Stop()
	if !n.Started {
		t.Fatal("first EnsureNode should start a node")
	}
	again, err := EnsureNode(context.Background(), opt)
	if err != nil || again.Started {
		t.Fatalf("second EnsureNode: started=%v err=%v", again != nil && again.Started, err)
	}
	again.Stop() // no-op for an attached node

	calls, events, closeAll, err := Connect(n.Socket)
	if err != nil {
		t.Fatal(err)
	}
	defer closeAll()
	var info map[string]any
	if err := calls.Call("node.info", nil, &info); err != nil || info["short"] == "" {
		t.Fatalf("node.info: %v %v", info, err)
	}
	if err := calls.Call("profile.set", map[string]any{"name": "Balu"}, nil); err != nil {
		t.Fatal(err)
	}
	got := make(chan map[string]any, 1)
	go func() {
		e, err := events.Next()
		if err == nil {
			got <- e
		}
		close(got)
	}()
	var r struct {
		Contacts []Contact `json:"contacts"`
	}
	if err := calls.CallLong("contact.list", nil, &r); err != nil || len(r.Contacts) != 0 {
		t.Fatalf("contact.list: %v %v", r, err)
	}
	n.Stop()
	select {
	case <-n.Done():
	case <-time.After(15 * time.Second):
		t.Fatal("node did not stop")
	}
	if Alive(n.Socket) {
		t.Fatal("node still answers after Stop")
	}
	<-got // the event stream ends (or delivered an event) once the node is gone
}
