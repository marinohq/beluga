package system

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	zalando "github.com/zalando/go-keyring"
	"golang.org/x/sys/unix"

	"github.com/marinohq/beluga/beluga-go/internal/client"
	"github.com/marinohq/beluga/beluga-go/internal/identity"
	"github.com/marinohq/beluga/beluga-go/internal/keyring"
)

// Where a new key may go: a permanent, unlocked collection, and nowhere else. Finding out asks nobody.
func TestDurable(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		def    string
		names  []string
		locked string
		want   string // "" for nowhere
	}{
		{"login", "work", []string{"login", "work", "session"}, "", "login"},
		{"default without login", "kdewallet", []string{"kdewallet", "session"}, "", "kdewallet"},
		{"login locked, default open", "work", []string{"login", "work"}, "login", "work"},
		{"session is the default", "session", []string{"session"}, "", ""},
		{"login locked", "login", []string{"login", "session"}, "login", ""},
		{"default locked", "kdewallet", []string{"kdewallet"}, "kdewallet", ""},
		{"neither login nor default", "", []string{"other", "session"}, "", ""},
		{"default that is gone", "gone", []string{"session"}, "", ""},
		{"not a collection's own path", "a/b", []string{"a/b"}, "", ""},
		{"not one of the service's", "unlisted", []string{"unlisted"}, "", ""},
		{"nothing", "", nil, "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			addr := startBus(t)
			f := startFake(t, addr, c.def, c.names...)
			f.set(func() { f.unlisted = col("unlisted") })
			if c.locked != "" {
				f.set(func() { f.locked[col(c.locked)] = true })
			}
			st, err := known(addr).Durable()
			if c.want == "" {
				if !errors.Is(err, keyring.ErrUnavailable) {
					t.Fatalf("%v %v", st, err)
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				if err := st.Set("id", "key"); err != nil {
					t.Fatal(err)
				}
				if got := f.where("id"); !slices.Equal(got, []string{c.want}) {
					t.Fatalf("kept in %v", got)
				}
				if v, err := st.Get("id"); err != nil || v != "key" {
					t.Fatalf("%q %v", v, err)
				}
				if _, err := st.Get("other"); !errors.Is(err, keyring.ErrNotFound) {
					t.Fatalf("%v", err)
				}
				if err := st.Delete("id"); err != nil || f.count() != 0 {
					t.Fatalf("%v", err)
				}
				_ = st.Close()
			}
			f.quiet(t)
		})
	}
}

// The test itself holds org.freedesktop.secrets, with a login collection: the name is not enough.
func TestUnknownProgram(t *testing.T) {
	t.Parallel()
	addr := startBus(t)
	f := startFake(t, addr, "login", "login")
	if r, err := f.conn.RequestName(gnomeName, dbus.NameFlagDoNotQueue); err != nil || r != dbus.RequestNameReplyPrimaryOwner {
		t.Fatal(err)
	}
	kr := Keyring{address: addr}
	if _, err := kr.Durable(); !errors.Is(err, keyring.ErrUnavailable) {
		t.Fatalf("%v", err)
	}
	if k, err := keyring.Resolve(context.Background(), kr, t.TempDir(), nil); err != nil || k.Source != keyring.None || k.Available || f.count() != 0 {
		t.Fatalf("%+v %v", k, err)
	}
	f.quiet(t)
}

const helperEnv = "BELUGA_KEYRING_TEST_HELPER"

// helper is a process that hides its executable from its own user, as a program with a file capability does.
func helper() {
	if err := os.WriteFile("/proc/self/comm", []byte(os.Getenv(helperEnv)), 0o600); err != nil { //nolint:gosec // a fixed path, in a test
		panic(err)
	}
	if err := unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0); err != nil {
		panic(err)
	}
	_, _ = os.Stdout.WriteString("ready\n")
	time.Sleep(time.Minute)
}

// start runs a program and returns its /proc directory, once it said something (or at once, if it says nothing).
func start(t *testing.T, wait bool, env []string, name string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(context.Background(), name, args...) //nolint:gosec // a test's own programs
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	if wait {
		if _, err := out.Read(make([]byte, 16)); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join("/proc", strconv.Itoa(cmd.Process.Pid))
}

func TestProduct(t *testing.T) { // not parallel: changes products
	yes, no := func() bool { return true }, func() bool { return false }
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Fatal(err)
	}
	if sleep, err = filepath.EvalSymlinks(sleep); err != nil {
		t.Fatal(err)
	}
	products[filepath.Base(sleep)] = "test"
	defer delete(products, filepath.Base(sleep))
	if p, err := product(start(t, false, nil, sleep, "60"), no); err != nil || p != "test" {
		t.Errorf("a program of the system: %q %v", p, err)
	}
	delete(products, filepath.Base(sleep))
	if _, err := product(start(t, false, nil, sleep, "60"), yes); err == nil {
		t.Error("a program that isn't on the list")
	}
	data, err := os.ReadFile(sleep) //nolint:gosec // the system's
	if err != nil {
		t.Fatal(err)
	}
	for name := range products { // anyone can make a file of that name, and take GNOME Keyring's bus name
		copied := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(copied, data, 0o700); err != nil { //nolint:gosec // a program
			t.Fatal(err)
		}
		if os.Getuid() == 0 {
			break
		}
		if _, err := product(start(t, false, nil, copied, "60"), yes); err == nil {
			t.Errorf("%s in a home directory", name)
		}
	}
	if os.Getuid() == 0 {
		return // root sees every executable
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	gnome := start(t, true, []string{helperEnv + "=" + gnomeComm}, self)
	if p, err := product(gnome, yes); err != nil || p != "GNOME Keyring" {
		t.Errorf("hidden executable: %q %v", p, err)
	}
	if _, err := product(gnome, no); err == nil {
		t.Error("hidden executable without GNOME Keyring's name")
	}
	if _, err := product(start(t, true, []string{helperEnv + "=other"}, self), yes); err == nil {
		t.Error("hidden executable of another program")
	}
	dir := t.TempDir() // the kernel doesn't treat it as privileged
	if err := os.WriteFile(filepath.Join(dir, "comm"), []byte(gnomeComm+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := product(dir, yes); err == nil {
		t.Error("no executable at all")
	}
}

// What was checked is what is written to: a default that moves, a login collection that appears, another program that
// takes the name.
func TestKeyGoesWhereItWasChecked(t *testing.T) {
	t.Parallel()
	addr := startBus(t)
	f := startFake(t, addr, "kdewallet", "kdewallet", "session")
	st, err := known(addr).Durable()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	f.set(func() { f.def = sessionPath; f.locked[loginPath] = false })
	if err := st.Set("a", "1"); err != nil || !slices.Equal(f.where("a"), []string{"kdewallet"}) {
		t.Fatalf("%v %v", err, f.where("a"))
	}
	f.put("session", "a", "elsewhere")
	if v, err := st.Get("a"); err != nil || v != "1" {
		t.Fatalf("read from elsewhere: %q %v", v, err)
	}
	if _, err := f.conn.ReleaseName(ssName); err != nil {
		t.Fatal(err)
	}
	g := startFake(t, addr, "kdewallet", "kdewallet")
	if err := st.Set("b", "2"); err != nil || len(g.where("b")) != 0 || len(f.where("b")) != 1 {
		t.Fatalf("%v", err)
	}
	_ = f.conn.Close()
	if err := st.Set("c", "3"); err == nil || len(g.where("c")) != 0 {
		t.Fatalf("written to another program: %v", err)
	}
}

// It locks, or does something else, after it was checked: no key, no question, nothing left behind.
func TestLockedAfterTheCheck(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*fakeService){
		"refuses":   func(f *fakeService) { f.locked[loginPath] = true },
		"asks":      func(f *fakeService) { f.asks = loginPath },
		"elsewhere": func(f *fakeService) { f.misplaces = sessionPath },
	} {
		addr := startBus(t)
		f := startFake(t, addr, "login", "login", "session")
		st, err := known(addr).Durable()
		if err != nil {
			t.Fatal(err)
		}
		f.set(func() { change(f) })
		if err := st.Set("a", "1"); err == nil || f.count() != 0 {
			t.Errorf("%s: %v, %d entries", name, err, f.count())
		}
		f.quiet(t)
		f.set(func() {
			if name == "asks" && f.dismissed != 1 {
				t.Error("the question is still waiting")
			}
		})
		_ = st.Close()
	}
}

func saved(t *testing.T, dir string, key []byte) {
	t.Helper()
	id, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "identity.cbor")
	if key == nil {
		err = id.Save(path)
	} else {
		err = id.SaveEncrypted(path, key, identity.KDFParams{Passes: 1, MemoryKiB: 8 << 10, Lanes: 1})
	}
	if err != nil {
		t.Fatal(err)
	}
}

// A start asks nothing of a locked keyring, and an install without a key there stays as it is.
func TestStartAsksNothing(t *testing.T) {
	t.Parallel()
	addr := startBus(t)
	f := startFake(t, addr, "login", "login", "session")
	f.set(func() { f.locked[loginPath] = true })
	fresh, clean := t.TempDir(), t.TempDir()
	saved(t, clean, nil)
	for _, dir := range []string{fresh, clean} {
		if k, err := keyring.Resolve(context.Background(), known(addr), dir, nil); err != nil || k.Source != keyring.None || k.Available {
			t.Fatalf("%+v %v", k, err)
		}
		if _, err := keyring.NewKey(context.Background(), known(addr), dir); !errors.Is(err, keyring.ErrUnavailable) {
			t.Fatalf("%v", err)
		}
	}
	if f.count() != 0 {
		t.Fatal("a key was kept")
	}
	f.quiet(t)
}

// An encrypted install opens whatever became of its keyring, as long as the key is in it.
func TestEncryptedInstallOpens(t *testing.T) {
	t.Parallel()
	addr, dir := startBus(t), t.TempDir()
	f := startFake(t, addr, "work", "work", "session")
	k, err := keyring.Resolve(context.Background(), known(addr), dir, nil)
	if err != nil || k.Source != keyring.FromKeyring || !k.Available {
		t.Fatalf("%+v %v", k, err)
	}
	saved(t, dir, k.Passphrase)
	opens := func(what string, kr Keyring) {
		t.Helper()
		if got, err := keyring.Resolve(context.Background(), kr, dir, nil); err != nil || string(got.Passphrase) != string(k.Passphrase) {
			t.Errorf("%s: %v", what, err)
		}
	}
	opens("as before", known(addr))
	opens("not on the list", unknown(addr))
	f.set(func() { f.def = sessionPath; f.locked[loginPath] = false })
	opens("another default, and a login collection", known(addr))
	f.set(func() { f.def = noPath })
	opens("no default", known(addr))
	f.quiet(t) // none of that asked anything
	f.set(func() { f.locked[col("work")] = true })
	opens("locked", known(addr)) // here the user is asked: their data can't be opened otherwise
	f.set(func() { f.locked[col("work")] = true; f.hides = true; f.def = col("work") })
	opens("locked, and not searched", unknown(addr))
	f.set(func() {
		if f.shown != 2 {
			t.Errorf("%d questions", f.shown)
		}
	})
	f.set(func() { f.locked[col("work")] = true; f.dismiss = true })
	if _, err := keyring.Resolve(context.Background(), known(addr), dir, nil); !errors.Is(err, keyring.ErrKeyMissing) {
		t.Errorf("the user said no: %v", err)
	}
	f.set(func() { // a key from before the list, in a collection that isn't on it
		f.locked[col("work")] = false
		for _, it := range f.items {
			it.col = sessionPath
		}
	})
	opens("in the session collection", known(addr))
}

// With several entries the one go-keyring would have found wins; the others may be old.
func TestPreferredEntryWins(t *testing.T) {
	t.Parallel()
	addr := startBus(t)
	f := startFake(t, addr, "work", "aaa", "work", "login")
	f.put("aaa", "/p", "old")
	f.put("login", "/p", "new")
	if v, err := known(addr).Get("/p"); err != nil || v != "new" {
		t.Fatalf("%q %v", v, err)
	}
	if err := known(addr).Delete("/p"); err != nil || f.count() != 0 {
		t.Fatalf("%v", err)
	}
	if _, err := known(addr).Get("/p"); !errors.Is(err, keyring.ErrNotFound) {
		t.Fatalf("%v", err)
	}
}

// Entries are the same as go-keyring's (Beluga before this change), both ways.
func TestEntriesOfOtherVersions(t *testing.T) { // not parallel: go-keyring reads the environment
	addr := startBus(t)
	startFake(t, addr, "login", "login")
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", addr)
	if err := zalando.Set(service, "old", "v"); err != nil {
		t.Fatal(err)
	}
	kr := known("")
	if v, err := kr.Get("old"); err != nil || v != "v" {
		t.Fatalf("%q %v", v, err)
	}
	st, err := kr.Durable()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Set("new", "w"); err != nil {
		t.Fatal(err)
	}
	if v, err := zalando.Get(service, "new"); err != nil || v != "w" {
		t.Fatalf("%q %v", v, err)
	}
}

// Without a bus there is no keyring, and none is started.
func TestNoBus(t *testing.T) { // not parallel: changes the environment
	dir := t.TempDir()
	mark := filepath.Join(dir, "started")
	if err := os.WriteFile(filepath.Join(dir, "dbus-launch"), []byte("#!/bin/sh\n: > "+mark+"\n"), 0o700); err != nil { //nolint:gosec // a program
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("XDG_RUNTIME_DIR", dir)
	for _, addr := range []string{"", "autolaunch:", "unix:path=" + dir + "/none"} {
		t.Setenv("DBUS_SESSION_BUS_ADDRESS", addr)
		if _, err := (Keyring{}).Durable(); !errors.Is(err, keyring.ErrUnavailable) {
			t.Errorf("%q: %v", addr, err)
		}
		if _, err := (Keyring{}).Get("a"); !errors.Is(err, keyring.ErrUnavailable) {
			t.Errorf("%q: %v", addr, err)
		}
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("a bus was started")
	}
	addr := startBus(t)
	if err := os.Symlink(strings.TrimPrefix(addr[:strings.IndexByte(addr+",", 44)], "unix:path="), filepath.Join(dir, "bus")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "")
	if _, err := (Keyring{}).Durable(); !errors.Is(err, keyring.ErrUnavailable) { // a bus, and nobody on it
		t.Errorf("%v", err)
	}
	startFake(t, addr, "login", "login")
	if _, err := known("").Durable(); err != nil {
		t.Errorf("the bus in the runtime folder: %v", err)
	}
}

// belugad on an encrypted install whose keyring asks and nobody answers: told to stop, it stops; left alone, it gives up
// in time for the app that started it to offer the passphrase.
func TestNobodyAnswersTheKeyring(t *testing.T) { // not parallel: changes the environment
	if testing.Short() {
		t.Skip("waits for the time limit")
	}
	work, err := os.MkdirTemp("", "bgn") // short: the socket path is limited
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(work) }()
	bin, dir := filepath.Join(work, "belugad"), filepath.Join(work, "d")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", bin, "../../../cmd/belugad") //nolint:gosec // test build
	build.Env = append(os.Environ(), "HOME="+realHome)
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	addr := startBus(t)
	f := startFake(t, addr, "login", "login")
	key, err := keyring.NewKey(context.Background(), known(addr), dir)
	if err != nil {
		t.Fatal(err)
	}
	saved(t, dir, key)
	path := filepath.Join(dir, "identity.cbor")
	before, err := os.ReadFile(path) //nolint:gosec // test file
	if err != nil {
		t.Fatal(err)
	}
	f.set(func() { f.locked[loginPath] = true; f.silent = true })
	shown := func() (n int) { f.set(func() { n = f.shown }); return n }
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", addr)
	t.Setenv("BELUGA_KEYRING", "")
	t.Setenv("BELUGA_PASSPHRASE", "")
	args := []string{"--listen", "/ip4/127.0.0.1/tcp/0", "--lan=false", "--dht=false", "--upnp=false"}

	cmd := exec.CommandContext(t.Context(), bin, append([]string{"--data", dir}, args...)...) //nolint:gosec // just built
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill() }()
	for deadline := time.Now().Add(10 * time.Second); shown() == 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the user was not asked")
		}
	}
	start := time.Now()
	_ = cmd.Process.Signal(syscall.SIGTERM)
	if err := cmd.Wait(); time.Since(start) > 5*time.Second {
		t.Errorf("stopped after %s (%v)", time.Since(start), err)
	}

	start = time.Now()
	n, err := client.EnsureNode(context.Background(), client.NodeOptions{DataDir: dir, Belugad: bin, Args: args})
	if err == nil {
		n.Stop()
	}
	if !errors.Is(err, client.ErrKey) {
		t.Errorf("after %s: %v", time.Since(start), err)
	}
	if shown() != 2 { // one for each start
		t.Errorf("%d questions", shown())
	}
	after, err := os.ReadFile(path) //nolint:gosec // test file
	if err != nil || string(after) != string(before) {
		t.Errorf("the identity changed: %v", err)
	}
	// The way back: the key as a passphrase opens it without the keyring.
	n, err = client.EnsureNode(context.Background(), client.NodeOptions{DataDir: dir, Belugad: bin, Args: args, Passphrase: string(key)})
	if err != nil {
		t.Fatal(err)
	}
	n.Stop()
}
