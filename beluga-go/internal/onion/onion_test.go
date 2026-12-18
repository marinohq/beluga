package onion

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const id56 = "abcdefghijklmnopqrstuvwxyz234567abcdefghijklmnopqrstuvwx"

// fakeControl answers the few commands this package sends, like tor does.
func fakeControl(t *testing.T, cookie []byte) string {
	t.Helper()
	var lc net.ListenConfig
	l, err := lc.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		r := bufio.NewReader(c)
		authed := false
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			cmd := strings.TrimRight(line, "\r\n")
			reply := "510 Unrecognized command\r\n"
			switch {
			case cmd == "AUTHENTICATE "+strings.ToLower(hexOf(cookie)):
				authed, reply = true, "250 OK\r\n"
			case strings.HasPrefix(cmd, "AUTHENTICATE"):
				reply = "515 Authentication failed\r\n"
			case !authed:
				reply = "514 Authentication required\r\n"
			case cmd == "GETINFO net/listeners/socks":
				reply = "250-net/listeners/socks=\"127.0.0.1:9150\"\r\n250 OK\r\n"
			case strings.HasPrefix(cmd, "ADD_ONION NEW:ED25519-V3 Port=7401,127.0.0.1:"):
				reply = "250-ServiceID=" + id56 + "\r\n250-PrivateKey=ED25519-V3:c2VjcmV0\r\n250 OK\r\n"
			case strings.HasPrefix(cmd, "ADD_ONION ED25519-V3:c2VjcmV0 "):
				reply = "250-ServiceID=" + id56 + "\r\n250 OK\r\n"
			case cmd == "DEL_ONION "+id56, cmd == "SETCONF DisableNetwork=1", cmd == "SETCONF DisableNetwork=0",
				cmd == "TAKEOWNERSHIP", cmd == "RESETCONF __OwningControllerProcess":
				reply = "250 OK\r\n"
			case cmd == "GETINFO status/bootstrap-phase":
				reply = "250-status/bootstrap-phase=NOTICE BOOTSTRAP PROGRESS=100 TAG=done SUMMARY=\"Done\"\r\n250 OK\r\n"
			}
			if _, err := io.WriteString(c, reply); err != nil {
				return
			}
		}
	}()
	return l.Addr().String()
}

func hexOf(b []byte) string {
	const digits = "0123456789abcdef"
	out := make([]byte, 0, 2*len(b))
	for _, x := range b {
		out = append(out, digits[x>>4], digits[x&15])
	}
	return string(out)
}

func TestControl(t *testing.T) {
	t.Parallel()
	cookie := []byte("0123456789abcdef0123456789abcdef")
	dir := t.TempDir()
	cf := filepath.Join(dir, "cookie")
	if err := os.WriteFile(cf, cookie, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := DialControl(ctx, fakeControl(t, cookie), cf)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if s, err := c.GetInfo(ctx, "net/listeners/socks"); err != nil || s != "127.0.0.1:9150" {
		t.Fatalf("socks %q %v", s, err)
	}
	svc, err := c.AddOnion(ctx, "", 7401, "127.0.0.1:5555")
	if err != nil || svc.ID != id56 || svc.Key != "ED25519-V3:c2VjcmV0" {
		t.Fatalf("new %+v %v", svc, err)
	}
	again, err := c.AddOnion(ctx, svc.Key, 7401, "127.0.0.1:5555")
	if err != nil || again.ID != id56 || again.Key != svc.Key {
		t.Fatalf("same key %+v %v", again, err)
	}
	if err := c.DelOnion(ctx, svc.ID); err != nil {
		t.Fatalf("del: %v", err)
	}
	if err := c.DelOnion(ctx, "x\r\nSIGNAL HALT"); !errors.Is(err, ErrControl) {
		t.Fatalf("a bad ID was sent: %v", err)
	}
	if err := c.Renetwork(ctx); err != nil {
		t.Fatalf("renetwork: %v", err)
	}
	if _, err := c.AddOnion(ctx, "ED25519-V3:x Port=1,evil", 7401, "127.0.0.1:1"); !errors.Is(err, ErrControl) {
		t.Fatalf("a key that adds words was sent: %v", err)
	}
	if _, err := c.Do(ctx, "GETINFO x\r\nSIGNAL HALT"); !errors.Is(err, ErrControl) {
		t.Fatalf("two commands in one: %v", err)
	}
	if _, err := c.Do(ctx, "NOPE"); !errors.Is(err, ErrControl) {
		t.Fatalf("error reply: %v", err)
	}
}

// Tor can create its control-port file before it writes the address into it: attach keeps waiting until there is
// an address, instead of dialling "" and giving up on the onion route.
func TestAttachWaitsForTheAddress(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cookie := []byte("0123456789abcdef0123456789abcdef")
	dir := t.TempDir()
	cf := filepath.Join(dir, "cookie")
	pf := filepath.Join(dir, "control-port")
	for _, f := range []struct{ path, data string }{{cf, string(cookie)}, {pf, ""}} {
		if err := os.WriteFile(f.path, []byte(f.data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	tor := &Tor{done: make(chan struct{})}
	errc := make(chan error, 1)
	go func() { errc <- tor.attach(ctx, pf, cf) }()

	// Still waiting on the empty file (a slow machine can only make this pass, never fail).
	select {
	case err := <-errc:
		t.Fatalf("attach ended on an empty port file: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	if err := os.WriteFile(pf, []byte("PORT="+fakeControl(t, cookie)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := <-errc; err != nil {
		t.Fatalf("attach once the address is there: %v", err)
	}
	_ = tor.ctrl.Close()
	if got := tor.Socks(); got != "127.0.0.1:9150" {
		t.Fatalf("SOCKS port %q, want the one tor reported", got)
	}
}

func TestControlWrongCookie(t *testing.T) {
	t.Parallel()
	cf := filepath.Join(t.TempDir(), "cookie")
	if err := os.WriteFile(cf, []byte("ffffffffffffffffffffffffffffffff"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := DialControl(context.Background(), fakeControl(t, []byte("0123456789abcdef0123456789abcdef")), cf); !errors.Is(err, ErrControl) {
		t.Fatalf("err %v", err)
	}
}

// fakeSocks accepts one SOCKS5 CONNECT to want:port and then echoes, or refuses anything else (reply 0xF2:
// introduction failed, what tor with ExtendedErrors says for an onion service nobody answers at).
func fakeSocks(t *testing.T, want string, port int) string {
	t.Helper()
	var lc net.ListenConfig
	l, err := lc.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = c.Close() }()
				b := make([]byte, 3)
				if _, err := io.ReadFull(c, b); err != nil {
					return
				}
				_, _ = c.Write([]byte{5, 0})
				head := make([]byte, 5)
				if _, err := io.ReadFull(c, head); err != nil {
					return
				}
				host := make([]byte, int(head[4])+2)
				if _, err := io.ReadFull(c, host); err != nil {
					return
				}
				name, p := string(host[:len(host)-2]), int(binary.BigEndian.Uint16(host[len(host)-2:]))
				if name != want || p != port {
					_, _ = c.Write([]byte{5, 0xF2, 0, 1, 0, 0, 0, 0, 0, 0})
					return
				}
				_, _ = c.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
				_, _ = io.Copy(c, c)
			}()
		}
	}()
	return l.Addr().String()
}

func TestDialSocks(t *testing.T) {
	t.Parallel()
	proxy := fakeSocks(t, id56+".onion", 7401)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := DialSocks(ctx, proxy, id56+".onion", 7401)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 4)
	if _, err := io.ReadFull(c, b); err != nil || string(b) != "ping" {
		t.Fatalf("%q %v", b, err)
	}
	_ = c.Close()
	_, err = DialSocks(ctx, proxy, strings.Repeat("b", 56)+".onion", 7401)
	var se *SocksError
	if !errors.Is(err, ErrSocks) || !errors.As(err, &se) || se.Code != 0xF2 || !strings.Contains(se.Reason(), "nobody answers") {
		t.Fatalf("unreachable: %v", err)
	}
	if _, err := DialSocks(ctx, proxy, "", 7401); !errors.Is(err, ErrSocks) {
		t.Fatalf("empty host: %v", err)
	}
}

func TestValidID(t *testing.T) {
	t.Parallel()
	for id, ok := range map[string]bool{id56: true, strings.ToUpper(id56): false, id56[:55]: false, id56[:55] + "1": false, "": false} {
		if ValidID(id) != ok {
			t.Errorf("%q: want %v", id, ok)
		}
	}
}

// With a real tor (BELUGA_TOR names it), the onion route works end to end: start, publish, reach it from a second
// tor. Off by default: it needs the Tor network.
func TestLiveTor(t *testing.T) {
	bin := os.Getenv("BELUGA_TOR")
	if bin == "" {
		t.Skip("set BELUGA_TOR to a tor program to run this against the Tor network")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	a, err := Start(ctx, bin, filepath.Join(t.TempDir(), "a"))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Stop()
	b, err := Start(ctx, bin, filepath.Join(t.TempDir(), "b"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Stop()
	var lc net.ListenConfig
	l, err := lc.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { _, _ = io.Copy(c, c); _ = c.Close() }()
		}
	}()
	svc, err := a.Control().AddOnion(ctx, "", 7401, l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	var c net.Conn
	for c == nil { // the descriptor may take a few seconds to reach the directories
		if c, err = DialSocks(ctx, b.Socks(), svc.ID+".onion", 7401); err != nil {
			if ctx.Err() != nil {
				t.Fatal(err)
			}
			time.Sleep(2 * time.Second) // tor answers at once while it has no descriptor: don't spin
		}
	}
	defer func() { _ = c.Close() }()
	if _, err := c.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "ping" {
		t.Fatalf("%q %v", buf, err)
	}
	// After a network change: both tors drop their connections and build new ones; the service is published again
	// under the same key, and it is reached through b's SOCKS port wherever tor put it now, and from a itself.
	if err := a.Renetwork(ctx); err != nil {
		t.Fatal(err)
	}
	if err := b.Renetwork(ctx); err != nil {
		t.Fatal(err)
	}
	if err := a.Control().DelOnion(ctx, svc.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Control().AddOnion(ctx, svc.Key, 7401, l.Addr().String()); err != nil {
		t.Fatal(err)
	}
	for name, via := range map[string]*Tor{"b": b, "a": a} {
		var c2 net.Conn
		for c2 == nil {
			if c2, err = DialSocks(ctx, via.Socks(), svc.ID+".onion", 7401); err != nil {
				t.Logf("via %s: %v", name, err)
				if ctx.Err() != nil {
					t.Fatal(err)
				}
				time.Sleep(2 * time.Second)
			}
		}
		_ = c2.Close()
	}
}

// locateFrom finds tor in each layout a release ships: beside the program (archives), ../lib/beluga/tor (Linux
// packages) and ../Resources/tor (the macOS app, whose program is in Contents/MacOS).
func TestLocateLayouts(t *testing.T) {
	name := "tor"
	if runtime.GOOS == "windows" {
		name = "tor.exe"
	}
	for _, rel := range []string{"tor", "../lib/beluga/tor", "../Resources/tor"} {
		t.Run(rel, func(t *testing.T) {
			root := t.TempDir()
			bin := filepath.Join(root, "MacOS")
			want := filepath.Join(bin, filepath.FromSlash(rel), name)
			if err := os.MkdirAll(filepath.Dir(want), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(want, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			if got, err := locateFrom(bin); err != nil || filepath.Clean(got) != filepath.Clean(want) {
				t.Fatalf("%q %v, want %q", got, err, want)
			}
		})
	}
	if _, err := locateFrom(t.TempDir()); !errors.Is(err, ErrNoTor) {
		t.Fatalf("empty folder: %v", err)
	}
}

// Locate finds tor beside the program or where the Linux packages put it, and nothing when there is none.
func TestLocate(t *testing.T) {
	t.Setenv("BELUGA_TOR", "")
	if p, err := Locate(); err == nil {
		t.Skipf("a tor is installed next to the test binary: %s", p)
	}
	exe := filepath.Join(t.TempDir(), "tor")
	if err := os.WriteFile(exe, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BELUGA_TOR", exe)
	if p, err := Locate(); err != nil || p != exe {
		t.Fatalf("%q %v", p, err)
	}
	t.Setenv("BELUGA_TOR", filepath.Dir(exe)) // a folder is not a program
	if _, err := Locate(); !errors.Is(err, ErrNoTor) {
		t.Fatalf("err %v", err)
	}
}
