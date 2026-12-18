package onion

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ErrNoTor means no tor program was found next to the app (or in $BELUGA_TOR).
var ErrNoTor = errors.New("onion: no tor here")

// Locate finds the tor program: $BELUGA_TOR if set, else tor/tor (tor.exe on Windows) next to this program, as the
// archives ship it, else ../lib/beluga/tor/tor from it, as the Linux packages do (/usr/lib/beluga/tor), else
// ../Resources/tor/tor, as the macOS app carries it (Beluga.app/Contents/Resources/tor). Its libraries sit next to it.
func Locate() (string, error) {
	if p := os.Getenv("BELUGA_TOR"); p != "" {
		return checkExe(p)
	}
	exe, err := os.Executable()
	if err != nil {
		return "", ErrNoTor
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	return locateFrom(filepath.Dir(exe))
}

// locateFrom looks for tor in the places Locate names, relative to dir, the folder of the running program.
func locateFrom(dir string) (string, error) {
	name := "tor"
	if runtime.GOOS == "windows" {
		name = "tor.exe"
	}
	for _, p := range []string{
		filepath.Join(dir, "tor", name),
		filepath.Join(dir, "..", "lib", "beluga", "tor", name),
		filepath.Join(dir, "..", "Resources", "tor", name),
	} {
		if found, err := checkExe(p); err == nil {
			return found, nil
		}
	}
	return "", ErrNoTor
}

func checkExe(p string) (string, error) {
	fi, err := os.Stat(p) //nolint:gosec // the user's own $BELUGA_TOR, or the app's own folder
	if err != nil || !fi.Mode().IsRegular() {
		return "", ErrNoTor
	}
	return p, nil
}

// Tor is a running tor process that this node owns: it ends when the node closes the control connection or exits.
type Tor struct {
	cmd   *exec.Cmd
	ctrl  *Control
	mu    sync.Mutex
	socks string // guarded by mu; tor moves an "auto" port whenever its configuration changes (Renetwork)
	done  chan struct{}
}

// Start runs tor with its own state in dir (created 0700) and waits until it has joined the network: about 7 s the
// first time, 3 s once dir holds a recent consensus (measured). Ports are chosen by tor, on 127.0.0.1 only.
func Start(ctx context.Context, bin, dir string) (*Tor, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	portFile := filepath.Join(dir, "control-port")
	_ = os.Remove(portFile)
	args := []string{
		"--DataDirectory", dir,
		"--SocksPort", "127.0.0.1:auto ExtendedErrors", // tor then says why an onion service wasn't reached
		"--ControlPort", "127.0.0.1:auto",
		"--ControlPortWriteToFile", portFile,
		"--CookieAuthentication", "1",
		"--CookieAuthFile", filepath.Join(dir, "control-cookie"),
		"--__OwningControllerProcess", strconv.Itoa(os.Getpid()),
		"--ClientOnly", "1", // never a relay for strangers
		"--AvoidDiskWrites", "1",
		// A carrier's NAT forgets a connection idle for a few minutes without telling either side; tor's default
		// keepalive (5 minutes) lets the onion service's circuits die that way. A cell a minute costs a few bytes.
		"--KeepalivePeriod", "60",
		"--Log", "err stderr",
	}
	// Not ended with ctx, which only bounds the start: tor ends with the control connection (Stop).
	cmd := exec.CommandContext(context.WithoutCancel(ctx), bin, args...) //nolint:gosec // our shipped tor, our own arguments
	libs := filepath.Dir(bin)
	cmd.Env = append(os.Environ(), "LD_LIBRARY_PATH="+libs, "DYLD_LIBRARY_PATH="+libs)
	hideWindow(cmd)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("onion: start tor: %w", err)
	}
	t := &Tor{cmd: cmd, done: make(chan struct{})}
	go func() { _ = cmd.Wait(); close(t.done) }()
	if err := t.attach(ctx, portFile, filepath.Join(dir, "control-cookie")); err != nil {
		t.Stop()
		return nil, err
	}
	return t, nil
}

func (t *Tor) attach(ctx context.Context, portFile, cookie string) error {
	var addr string
	for {
		// The file can exist before tor has written the address into it: only an address ends the wait.
		if b, err := os.ReadFile(portFile); err == nil { //nolint:gosec // in our own data directory
			if addr = strings.TrimPrefix(strings.TrimSpace(string(b)), "PORT="); addr != "" {
				break
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.done:
			return errors.New("onion: tor exited at start")
		case <-time.After(50 * time.Millisecond):
		}
	}
	ctrl, err := DialControl(ctx, addr, cookie)
	if err != nil {
		return err
	}
	t.ctrl = ctrl
	// Tor ends when this connection closes, even if this process is killed before it can say so.
	if _, err := ctrl.Do(ctx, "TAKEOWNERSHIP"); err != nil {
		return err
	}
	if _, err := ctrl.Do(ctx, "RESETCONF __OwningControllerProcess"); err != nil {
		return err
	}
	if err := t.readSocks(ctx); err != nil {
		return err
	}
	for {
		phase, err := ctrl.GetInfo(ctx, "status/bootstrap-phase")
		if err != nil {
			return err
		}
		if strings.Contains(phase, "PROGRESS=100") {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// readSocks asks tor where its SOCKS port is now.
func (t *Tor) readSocks(ctx context.Context) error {
	socks, err := t.ctrl.GetInfo(ctx, "net/listeners/socks")
	if err != nil {
		return err
	}
	f := strings.Fields(socks)
	if len(f) == 0 {
		return fmt.Errorf("%w: no SOCKS port", ErrControl)
	}
	t.mu.Lock()
	t.socks = f[0]
	t.mu.Unlock()
	return nil
}

// Socks is the address of tor's SOCKS port (127.0.0.1:<port>). It can change (Renetwork): ask for each connection.
func (t *Tor) Socks() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.socks
}

// Renetwork makes tor drop every connection and build new ones (Control.Renetwork). Tor opens its SOCKS port again
// on another port when its configuration changes, so Socks says where it is afterwards.
func (t *Tor) Renetwork(ctx context.Context) error {
	if err := t.ctrl.Renetwork(ctx); err != nil {
		return err
	}
	return t.readSocks(ctx)
}

// Control is the authenticated control connection.
func (t *Tor) Control() *Control { return t.ctrl }

// Done is closed when the tor process has ended.
func (t *Tor) Done() <-chan struct{} { return t.done }

// Stop ends tor: closing the control connection makes it exit; a tor that doesn't within 5 s is killed.
func (t *Tor) Stop() {
	if t.ctrl != nil {
		_ = t.ctrl.Close()
	}
	select {
	case <-t.done:
		return
	case <-time.After(5 * time.Second):
	}
	_ = t.cmd.Process.Kill()
	<-t.done
}
