package keyring

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/identity"
)

// fake is a keyring in memory. Each field makes it fail in one way.
type fake struct {
	m        map[string]string
	getErr   error
	setErr   error
	garble   bool          // returns something else than was stored
	slow     time.Duration // as an unlock prompt nobody answers
	sets     int
	forgets  int
	lastData string
}

func newFake() *fake { return &fake{m: map[string]string{}} }

func (f *fake) Get(account string) (string, error) {
	time.Sleep(f.slow)
	f.lastData = account
	if f.getErr != nil {
		return "", f.getErr
	}
	v, ok := f.m[account]
	if !ok {
		return "", ErrNotFound
	}
	if f.garble {
		v += "?"
	}
	return v, nil
}

func (f *fake) Set(account, v string) error {
	time.Sleep(f.slow)
	f.sets++
	if f.setErr != nil {
		return f.setErr
	}
	f.m[account] = v
	return nil
}

func (f *fake) Delete(account string) error {
	f.forgets++
	delete(f.m, account)
	return nil
}

func saveIdentity(t *testing.T, dir string, pass string) {
	t.Helper()
	id, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "identity.cbor")
	if pass == "" {
		err = id.Save(path)
	} else {
		err = id.SaveEncrypted(path, []byte(pass), identity.KDFParams{Passes: 1, MemoryKiB: 8 << 10, Lanes: 1})
	}
	if err != nil {
		t.Fatal(err)
	}
}

// A new install gets a key of its own, written and read back before anything is encrypted with it, without a question.
func TestNewInstallIsProtected(t *testing.T) {
	t.Parallel()
	f, dir := newFake(), filepath.Join(t.TempDir(), "new")
	k, err := Resolve(f, dir, nil)
	if err != nil || k.Source != FromKeyring || len(k.Passphrase) < 32 || !k.Available {
		t.Fatalf("%+v %v", k, err)
	}
	if len(f.m) != 1 || f.m[f.lastData] != string(k.Passphrase) {
		t.Fatalf("stored %v", f.m)
	}
	again, err := Resolve(f, dir, nil) // stopped before the identity was written: the same key, not another one
	if err != nil || string(again.Passphrase) != string(k.Passphrase) || f.sets != 1 {
		t.Fatalf("%v %d", err, f.sets)
	}
	other, _ := Resolve(f, t.TempDir(), nil)
	if string(other.Passphrase) == string(k.Passphrase) {
		t.Fatal("two installs share a key")
	}
	saveIdentity(t, dir, string(k.Passphrase))
	moved := dir + " moved" // the key belongs to the folder, not to its path
	if err := os.Rename(dir, moved); err != nil {
		t.Fatal(err)
	}
	if k2, err := Resolve(f, moved, nil); err != nil || string(k2.Passphrase) != string(k.Passphrase) {
		t.Fatalf("moved folder: %v", err)
	}
	// A new folder at the old path: the old key is neither used nor overwritten, since the moved one needs it.
	k3, err := Resolve(f, dir, nil)
	if err != nil || k3.Source != FromKeyring || string(k3.Passphrase) == string(k.Passphrase) {
		t.Fatalf("new folder at the old path: %v", err)
	}
	if k2, err := Resolve(f, moved, nil); err != nil || string(k2.Passphrase) != string(k.Passphrase) {
		t.Fatalf("moved folder after that: %v", err)
	}
}

// A leftover entry for the folder's path (--remember-passphrase, a folder that was deleted and made again) never
// encrypts anything by itself: not an existing unprotected install, not a new one.
func TestLeftoverEntryIsNotUsed(t *testing.T) {
	t.Parallel()
	for _, exists := range []bool{true, false} {
		f, dir := newFake(), t.TempDir()
		abs, _ := filepath.Abs(dir)
		f.m[abs] = "from another time"
		if exists {
			saveIdentity(t, dir, "")
		}
		k, err := Resolve(f, dir, nil)
		if err != nil || string(k.Passphrase) == "from another time" || f.m[abs] != "from another time" {
			t.Fatalf("exists %v: %+v %v", exists, k, err)
		}
		if want := map[bool]Source{true: None, false: FromKeyring}[exists]; k.Source != want {
			t.Fatalf("exists %v: %s", exists, k.Source)
		}
	}
}

// Protecting an existing install is recorded on disk before the key is stored, so one that was cut off is finished at the
// next start. Without that record, or without its key, the install stays as it is.
func TestUnfinishedProtect(t *testing.T) {
	t.Parallel()
	f, dir := newFake(), t.TempDir()
	saveIdentity(t, dir, "")
	key, err := NewKey(f, dir) // what identity.protect does first; then the machine stops
	if err != nil {
		t.Fatal(err)
	}
	if k, err := Resolve(f, dir, nil); err != nil || k.Source != FromKeyring || string(k.Passphrase) != string(key) {
		t.Fatalf("%+v %v", k, err)
	}
	stored := f.m
	f.m = map[string]string{} // stopped before the key was stored
	if k, err := Resolve(f, dir, nil); err != nil || k.Source != None || len(k.Passphrase) != 0 || !k.Available || f.sets != 1 {
		t.Fatalf("%+v %v", k, err)
	}
	f.m = stored
	Drop(f, dir) // protecting failed: the record and the key go
	if k, err := Resolve(f, dir, nil); err != nil || k.Source != None || len(f.m) != 0 {
		t.Fatalf("%+v %v %v", k, err, f.m)
	}
}

// A Set that hangs past the timeout and completes later leaves an entry nothing refers to: it can't overwrite the key
// of a later, successful try, and no later start takes it for a key.
func TestLateSetIsHarmless(t *testing.T) { // not parallel: changes timeout
	old := timeout.Swap(int64(30 * time.Millisecond))
	defer timeout.Store(old)
	dir := t.TempDir()
	saveIdentity(t, dir, "")
	f := &lateKeyring{fake: newFake(), release: make(chan struct{}), done: make(chan struct{})}
	if _, err := NewKey(f, dir); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("%v", err)
	}
	f.hang.Store(false)
	key, err := NewKey(f, dir) // the user tries again, and it works
	if err != nil {
		t.Fatal(err)
	}
	saveIdentity(t, dir, string(key))
	close(f.release) // now the first one completes
	<-f.done
	k, err := Resolve(f, dir, nil)
	if err != nil || string(k.Passphrase) != string(key) {
		t.Fatalf("the late key replaced the real one: %v", err)
	}

	dir2 := t.TempDir() // the same for a new install that gave up and started unprotected
	g := &lateKeyring{fake: newFake(), release: make(chan struct{}), done: make(chan struct{})}
	if k, err := Resolve(g, dir2, nil); err != nil || k.Source != None {
		t.Fatalf("%+v %v", k, err)
	}
	saveIdentity(t, dir2, "")
	g.hang.Store(false)
	close(g.release)
	<-g.done
	if k, err := Resolve(g, dir2, nil); err != nil || k.Source != None || len(k.Passphrase) != 0 {
		t.Fatalf("%+v %v", k, err)
	}
}

// lateKeyring's first Set waits for release and then stores its secret all the same.
type lateKeyring struct {
	*fake
	mu      sync.Mutex
	hang    atomic.Bool
	once    sync.Once
	release chan struct{}
	done    chan struct{}
}

func (l *lateKeyring) Set(a, v string) error {
	first := false
	l.once.Do(func() { first = true; l.hang.Store(true) })
	if first {
		<-l.release
		defer close(l.done)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.fake.Set(a, v)
}

func (l *lateKeyring) Get(a string) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.fake.Get(a)
}

func (l *lateKeyring) Delete(a string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.fake.Delete(a)
}

// Without a usable keyring a new install starts as before, unprotected: never a failure, never a key that may be lost.
func TestNewInstallWithoutKeyring(t *testing.T) { // not parallel: changes timeout
	old := timeout.Swap(int64(50 * time.Millisecond))
	t.Cleanup(func() { timeout.Store(old) })
	for name, f := range map[string]*fake{
		"missing":       {m: map[string]string{}, getErr: errors.New("no D-Bus"), setErr: errors.New("no D-Bus")},
		"write refused": {m: map[string]string{}, setErr: errors.New("locked")},
		"read back":     {m: map[string]string{}, garble: true},
		"hangs":         {m: map[string]string{}, slow: time.Second},
	} {
		k, err := Resolve(f, t.TempDir(), nil)
		if err != nil || k.Source != None || len(k.Passphrase) != 0 || k.Available {
			t.Errorf("%s: %+v %v", name, k, err)
		}
		if name == "read back" && len(f.m) != 0 {
			t.Error("a key that can't be read back stayed in the keyring")
		}
	}
	if k, err := Resolve(nil, t.TempDir(), nil); err != nil || k.Source != None { // --keyring off
		t.Errorf("no keyring: %+v %v", k, err)
	}
}

// An existing unprotected install is never changed by itself.
func TestExistingInstallIsLeftAlone(t *testing.T) {
	t.Parallel()
	f, dir := newFake(), t.TempDir()
	saveIdentity(t, dir, "")
	k, err := Resolve(f, dir, nil)
	if err != nil || k.Source != None || len(k.Passphrase) != 0 || !k.Available || f.sets != 0 {
		t.Fatalf("%+v %v, %d writes", k, err, f.sets)
	}
}

func TestExplicitPassphraseWins(t *testing.T) {
	t.Parallel()
	f, dir := newFake(), t.TempDir()
	k, err := Resolve(f, dir, []byte("long sentence"))
	if err != nil || k.Source != FromPassphrase || string(k.Passphrase) != "long sentence" || f.sets != 0 {
		t.Fatalf("%+v %v", k, err)
	}
}

// A protected install whose key is gone doesn't start, and says what helps.
func TestKeyMissing(t *testing.T) { // not parallel: changes timeout
	old := timeout.Swap(int64(50 * time.Millisecond))
	t.Cleanup(func() { timeout.Store(old) })
	dir := t.TempDir()
	saveIdentity(t, dir, "secret")
	before, _ := os.ReadFile(filepath.Join(dir, "identity.cbor")) //nolint:gosec // test file
	for name, kr := range map[string]Keyring{
		"lost": newFake(), "locked": &fake{getErr: errors.New("locked")}, "hangs": &fake{slow: time.Second}, "none": nil,
	} {
		_, err := Resolve(kr, dir, nil)
		if !errors.Is(err, ErrKeyMissing) || !strings.Contains(err.Error(), "backup") || !strings.Contains(err.Error(), "passphrase") {
			t.Errorf("%s: %v", name, err)
		}
	}
	after, _ := os.ReadFile(filepath.Join(dir, "identity.cbor")) //nolint:gosec // test file
	if string(before) != string(after) {
		t.Fatal("the identity file changed")
	}
	f := newFake()
	abs, _ := filepath.Abs(dir)
	f.m[abs] = "secret"
	if k, err := Resolve(f, dir, nil); err != nil || string(k.Passphrase) != "secret" || k.Source != FromKeyring {
		t.Fatalf("%+v %v", k, err)
	}
}

// The identity file is gone but the data is there: never a new identity (and no new key) over it.
func TestIdentityMissing(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"beluga.db", "contacts.json"} {
		f, dir := newFake(), t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Resolve(f, dir, nil); !errors.Is(err, ErrIdentityMissing) || f.sets != 0 {
			t.Fatalf("%s: %v, %d writes", name, err, f.sets)
		}
		if _, err := Resolve(f, dir, []byte("given")); !errors.Is(err, ErrIdentityMissing) {
			t.Fatalf("%s with a passphrase: %v", name, err)
		}
	}
}

// Forgetting a key that Beluga made would lock the user out: nobody else knows it.
func TestForget(t *testing.T) {
	t.Parallel()
	f, dir := newFake(), t.TempDir()
	k, err := Resolve(f, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	saveIdentity(t, dir, string(k.Passphrase))
	if err := Forget(f, dir); !errors.Is(err, ErrOnlyCopy) || f.forgets != 0 {
		t.Fatalf("%v", err)
	}
	plain := t.TempDir()
	saveIdentity(t, plain, "the user's own")
	if err := Remember(f, plain, []byte("the user's own")); err != nil {
		t.Fatal(err)
	}
	if k, err := Resolve(f, plain, nil); err != nil || string(k.Passphrase) != "the user's own" {
		t.Fatalf("%v", err)
	}
	if err := Forget(f, plain); err != nil || f.forgets != 1 {
		t.Fatalf("%v", err)
	}
	if err := Forget(f, plain); err != nil { // already gone
		t.Fatal(err)
	}
}
