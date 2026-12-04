package client

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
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
	t.Setenv("BELUGA_KEYRING", "off") // never the developer's keyring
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

// pager answers chat.history in pages of two, like a node with long messages.
type pager struct {
	total int
	calls int
}

func (p *pager) Call(_ string, params, out any) error {
	p.calls++
	end := p.total
	if b, ok := params.(map[string]any)["before"].(string); ok {
		end, _ = strconv.Atoi(b)
	}
	start := max(0, end-2)
	var ms []map[string]any
	for i := start; i < end; i++ {
		ms = append(ms, map[string]any{"id": strconv.Itoa(i)})
	}
	b, _ := json.Marshal(map[string]any{"messages": ms, "more": start > 0})
	return json.Unmarshal(b, out)
}

func TestHistoryPages(t *testing.T) {
	for _, total := range []int{0, 1, 2, 7, 2000} {
		p := &pager{total: total}
		ms, err := History(p, "bob")
		if err != nil || len(ms) != min(total, HistoryLimit) {
			t.Fatalf("%d: %d messages, %v", total, len(ms), err)
		}
		for i, m := range ms {
			if m.ID != strconv.Itoa(total-len(ms)+i) {
				t.Fatalf("%d: message %d is %s", total, i, m.ID)
			}
		}
	}
	// A node from before paging says nothing about more.
	old := &pager{total: 1}
	if ms, err := History(old, "bob"); err != nil || len(ms) != 1 || old.calls != 1 {
		t.Fatalf("%v %v %d", ms, err, old.calls)
	}
}

// A shared connection that broke is opened again for the next call; the failed call isn't repeated (it may have
// reached the node).
func TestConnReconnects(t *testing.T) {
	sock := filepath.Join(shortDir(t), "s")
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	requests := make(chan string, 16)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				sc := bufio.NewScanner(conn)
				for sc.Scan() {
					requests <- sc.Text()
					var r struct{ ID int }
					_ = json.Unmarshal(sc.Bytes(), &r)
					if strings.Contains(sc.Text(), "break") {
						return // in the middle of the call
					}
					_, _ = fmt.Fprintf(conn, `{"jsonrpc":"2.0","id":%d,"result":{}}`+"\n", r.ID)
				}
			}()
		}
	}()
	calls, _, closeAll, err := Connect(sock)
	if err != nil {
		t.Fatal(err)
	}
	if err := calls.Call("break", nil, nil); err == nil {
		t.Fatal("a broken call succeeded")
	}
	if err := calls.Call("node.info", nil, nil); err != nil {
		t.Fatalf("after a broken call: %v", err)
	}
	closeAll()
	if err := calls.Call("node.info", nil, nil); err == nil {
		t.Fatal("closed connection reopened")
	}
	n := 0
	for len(requests) > 0 {
		if strings.Contains(<-requests, "break") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("the broken call was sent %d times", n)
	}
}

// A node whose data can't be opened is told apart from other failures, so an app can ask for the passphrase; the
// passphrase goes through the environment.
func TestEnsureNodeKeyMissing(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake belugad is a shell script")
	}
	dir := shortDir(t)
	bin := filepath.Join(dir, "belugad")
	script := "#!/bin/sh\necho \"args $*\" >&2\n[ \"$BELUGA_PASSPHRASE\" = sesame ] && exit 1\nexit 3\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil { //nolint:gosec // test script
		t.Fatal(err)
	}
	opt := NodeOptions{DataDir: dir, Belugad: bin, Wait: 5 * time.Second}
	if _, err := EnsureNode(context.Background(), opt); !errors.Is(err, ErrKey) {
		t.Fatalf("err = %v", err)
	}
	opt.Passphrase = "sesame"
	if _, err := EnsureNode(context.Background(), opt); err == nil || errors.Is(err, ErrKey) || strings.Contains(err.Error(), "sesame") {
		t.Fatalf("err = %v", err)
	}
}

// An app that carries the node starts itself with NodeCommand first; an explicit belugad still wins.
func TestNodeCommandSelf(t *testing.T) {
	t.Parallel()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin, args, err := nodeCommand(NodeOptions{DataDir: "/d", Self: true, Args: []string{"--lan=false"}})
	if err != nil || bin != exe || strings.Join(args, " ") != "node --data /d --lan=false" {
		t.Fatalf("self: %s %v %v", bin, args, err)
	}
	bin, args, err = nodeCommand(NodeOptions{DataDir: "/d", Self: true, Belugad: "/opt/belugad"})
	if err != nil || bin != "/opt/belugad" || strings.Join(args, " ") != "--data /d" {
		t.Fatalf("explicit: %s %v %v", bin, args, err)
	}
}
