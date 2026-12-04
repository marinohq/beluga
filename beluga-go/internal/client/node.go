package client

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/api"
	"github.com/marinohq/beluga/beluga-go/internal/config"
)

// NodeOptions say how to find or start a node for a data directory.
type NodeOptions struct {
	DataDir string
	Belugad string // the belugad binary; "" looks next to the running program, then on $PATH
	// Self starts the running program with NodeCommand first instead of belugad: the desktop app carries the node
	// (internal/daemon), so it needs no second program. An explicit Belugad still wins.
	Self bool
	Args []string      // extra belugad flags
	Wait time.Duration // how long to wait for the socket (default 30 s: a first start creates the identity)
	// Passphrase opens a protected data directory whose key isn't in the keyring (ErrKey). It goes to the child's
	// environment, never to its command line.
	Passphrase string
}

// NodeCommand is the first argument that makes a program with Self support run the node instead of itself.
const NodeCommand = "node"

// ExitKey is belugad's exit code when it can't open the data directory: the key that protects it is missing or wrong.
const ExitKey = 3

// ErrKey means belugad stopped with ExitKey. An app can ask for the passphrase (NodeOptions.Passphrase), or explain
// how to restore from a backup. Nothing was changed.
var ErrKey = errors.New("belugad can't open your data: the key is missing from the keyring, or the passphrase is wrong")

// Node is a node an app uses. Started says the app launched it, so it should stop it on exit.
type Node struct {
	Socket  string
	Started bool

	cmd    *exec.Cmd
	done   chan struct{} // closed when the child exits
	stderr *tailBuffer
	once   sync.Once
}

// Alive reports whether a node answers on socket. A socket file left by a crashed node does not count.
func Alive(socket string) bool {
	c, err := api.Dial(socket)
	if err != nil {
		return false
	}
	defer func() { _ = c.Close() }()
	return c.Call("node.info", nil, nil) == nil
}

// EnsureNode attaches to the node running for opt.DataDir, or starts belugad as a child and waits until its API
// answers. The child inherits the environment (BELUGA_PASSPHRASE) and finds a saved passphrase in the OS keyring.
func EnsureNode(ctx context.Context, opt NodeOptions) (*Node, error) {
	sock := config.SocketPath(opt.DataDir)
	if Alive(sock) { //nolint:contextcheck // api.Dial has its own 5 s timeout
		return &Node{Socket: sock}, nil
	}
	bin, args, err := nodeCommand(opt)
	if err != nil {
		return nil, err
	}
	// The child outlives ctx (which only bounds the wait below); Stop ends it.
	cmd := exec.CommandContext(context.WithoutCancel(ctx), bin, args...) //nolint:gosec // our own binary, flags built here
	if opt.Passphrase != "" {
		cmd.Env = append(os.Environ(), "BELUGA_PASSPHRASE="+opt.Passphrase)
	}
	tail := &tailBuffer{max: 4096}
	cmd.Stderr = tail
	cmd.SysProcAttr = childAttr()
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start belugad: %w", err)
	}
	n := &Node{Socket: sock, Started: true, cmd: cmd, done: make(chan struct{}), stderr: tail}
	go func() { _ = cmd.Wait(); close(n.done) }()

	wait := opt.Wait
	if wait <= 0 {
		wait = 30 * time.Second
	}
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-n.done:
			if cmd.ProcessState.ExitCode() == ExitKey {
				return nil, fmt.Errorf("%w (%s)", ErrKey, n.lastError())
			}
			return nil, fmt.Errorf("belugad stopped: %s", n.lastError())
		case <-ctx.Done():
			n.Stop()
			return nil, ctx.Err()
		case <-deadline.C:
			n.Stop()
			return nil, fmt.Errorf("belugad did not answer within %s", wait)
		case <-tick.C:
			if Alive(sock) { //nolint:contextcheck // api.Dial has its own 5 s timeout
				return n, nil
			}
		}
	}
}

// Stop ends a node the app started (a clean shutdown request, then a kill after 10 s; node_*.go). It does nothing
// for an attached node.
func (n *Node) Stop() {
	if n == nil || !n.Started {
		return
	}
	n.once.Do(func() {
		_ = terminate(n.cmd.Process)
		select {
		case <-n.done:
		case <-time.After(10 * time.Second):
			_ = n.cmd.Process.Kill()
			<-n.done
		}
	})
}

// Done is closed when a started node exits (nil for an attached node).
func (n *Node) Done() <-chan struct{} { return n.done }

// lastError is the last line belugad wrote, the reason it stopped.
func (n *Node) lastError() string {
	s := strings.TrimSpace(n.stderr.String())
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}
	if s == "" {
		return "no output"
	}
	return s
}

// belugadName is the daemon's file name ("belugad.exe" on Windows).
var belugadName = map[bool]string{true: "belugad.exe", false: "belugad"}[runtime.GOOS == "windows"]

// nodeCommand is the program and arguments that start the node for opt.
func nodeCommand(opt NodeOptions) (string, []string, error) {
	args := append([]string{"--data", opt.DataDir}, opt.Args...)
	if opt.Self && opt.Belugad == "" {
		exe, err := os.Executable()
		if err != nil {
			return "", nil, fmt.Errorf("find this program: %w", err)
		}
		return exe, append([]string{NodeCommand}, args...), nil
	}
	bin, err := findBelugad(opt.Belugad)
	return bin, args, err
}

func findBelugad(explicit string) (string, error) {
	if explicit != "" {
		return explicit, nil
	}
	if exe, err := os.Executable(); err == nil {
		p := filepath.Join(filepath.Dir(exe), belugadName)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
	}
	p, err := exec.LookPath(belugadName)
	if err != nil {
		return "", errors.New("belugad not found next to this program or on PATH")
	}
	return p, nil
}

// tailBuffer keeps the last max bytes written (belugad's stderr, for the error shown when it stops).
type tailBuffer struct {
	mu  sync.Mutex
	b   bytes.Buffer // guarded by mu
	max int
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b.Write(p)
	if over := t.b.Len() - t.max; over > 0 {
		t.b.Next(over)
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.b.String()
}
