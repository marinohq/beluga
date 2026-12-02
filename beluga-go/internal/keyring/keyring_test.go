package keyring

import (
	"context"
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
	// untrusted: it has no place known to last. asks counts the calls that may make the keyring ask the user something.
	untrusted bool
	asks      int
}

// fakeStore is the fake's durable place; its calls ask nobody.
type fakeStore struct{ *fake }

func (s fakeStore) Get(a string) (string, error) { return s.get(a) }
func (s fakeStore) Set(a, v string) error        { return s.set(a, v) }
func (s fakeStore) Delete(a string) error        { return s.del(a) }
func (s fakeStore) Close() error                 { return nil }

func (f *fake) Durable() (Store, error) {
	if f.untrusted {
		return nil, ErrUnavailable
	}
	return fakeStore{f}, nil
}

func (f *fake) Get(a string) (string, error) { f.asks++; return f.get(a) }
func (f *fake) Set(a, v string) error        { f.asks++; return f.set(a, v) }
func (f *fake) Delete(a string) error        { f.asks++; return f.del(a) }

func newFake() *fake { return &fake{m: map[string]string{}} }

func (f *fake) get(account string) (string, error) {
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

func (f *fake) set(account, v string) error {
	time.Sleep(f.slow)
	f.sets++
	if f.setErr != nil {
		return f.setErr
	}
	f.m[account] = v
	return nil
}

func (f *fake) del(account string) error {
	f.forgets++
	delete(f.m, account)
	return nil
}

// limit sets the keyring's time limit until the test ends. A short one belongs only around a call that is meant to run out
// of time: under the race detector on a busy CI runner, a call that answers at once can still take longer than that.
func limit(t *testing.T, d time.Duration) {
	t.Helper()
	old := timeout.Swap(int64(d))
	t.Cleanup(func() { timeout.Store(old) })
}

const ample = 10 * time.Second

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
	k, err := Resolve(context.Background(), f, dir, nil)
	if err != nil || k.Source != FromKeyring || len(k.Passphrase) < 32 || !k.Available {
		t.Fatalf("%+v %v", k, err)
	}
	if len(f.m) != 1 || f.m[f.lastData] != string(k.Passphrase) {
		t.Fatalf("stored %v", f.m)
	}
	again, err := Resolve(context.Background(), f, dir, nil) // stopped before the identity was written: the same key, not another one
	if err != nil || string(again.Passphrase) != string(k.Passphrase) || f.sets != 1 {
		t.Fatalf("%v %d", err, f.sets)
	}
	other, _ := Resolve(context.Background(), f, t.TempDir(), nil)
	if string(other.Passphrase) == string(k.Passphrase) {
		t.Fatal("two installs share a key")
	}
	saveIdentity(t, dir, string(k.Passphrase))
	moved := dir + " moved" // the key belongs to the folder, not to its path
	if err := os.Rename(dir, moved); err != nil {
		t.Fatal(err)
	}
	if k2, err := Resolve(context.Background(), f, moved, nil); err != nil || string(k2.Passphrase) != string(k.Passphrase) {
		t.Fatalf("moved folder: %v", err)
	}
	// A new folder at the old path: the old key is neither used nor overwritten, since the moved one needs it.
	k3, err := Resolve(context.Background(), f, dir, nil)
	if err != nil || k3.Source != FromKeyring || string(k3.Passphrase) == string(k.Passphrase) {
		t.Fatalf("new folder at the old path: %v", err)
	}
	if k2, err := Resolve(context.Background(), f, moved, nil); err != nil || string(k2.Passphrase) != string(k.Passphrase) {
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
		k, err := Resolve(context.Background(), f, dir, nil)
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
	key, err := NewKey(context.Background(), f, dir) // what identity.protect does first; then the machine stops
	if err != nil {
		t.Fatal(err)
	}
	if k, err := Resolve(context.Background(), f, dir, nil); err != nil || k.Source != FromKeyring || string(k.Passphrase) != string(key) {
		t.Fatalf("%+v %v", k, err)
	}
	stored := f.m
	f.m = map[string]string{} // stopped before the key was stored
	if k, err := Resolve(context.Background(), f, dir, nil); err != nil || k.Source != None || len(k.Passphrase) != 0 || !k.Available || f.sets != 1 {
		t.Fatalf("%+v %v", k, err)
	}
	f.m = stored
	Drop(context.Background(), f, dir) // protecting failed: the record and the key go
	if k, err := Resolve(context.Background(), f, dir, nil); err != nil || k.Source != None || len(f.m) != 0 {
		t.Fatalf("%+v %v %v", k, err, f.m)
	}
}

// A Set that hangs past the timeout and completes later leaves an entry nothing refers to: it can't overwrite the key
// of a later, successful try, and no later start takes it for a key.
func TestLateSetIsHarmless(t *testing.T) { // not parallel: changes timeout
	dir := t.TempDir()
	saveIdentity(t, dir, "")
	f := &lateKeyring{fake: newFake(), release: make(chan struct{}), done: make(chan struct{})}
	limit(t, 30*time.Millisecond)
	if _, err := NewKey(context.Background(), f, dir); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("%v", err)
	}
	f.hang.Store(false)
	limit(t, ample)
	key, err := NewKey(context.Background(), f, dir) // the user tries again, and it works
	if err != nil {
		t.Fatal(err)
	}
	saveIdentity(t, dir, string(key))
	close(f.release) // now the first one completes
	<-f.done
	k, err := Resolve(context.Background(), f, dir, nil)
	if err != nil || string(k.Passphrase) != string(key) {
		t.Fatalf("the late key replaced the real one: %v", err)
	}

	dir2 := t.TempDir() // the same for a new install that gave up and started unprotected
	g := &lateKeyring{fake: newFake(), release: make(chan struct{}), done: make(chan struct{})}
	limit(t, 30*time.Millisecond)
	if k, err := Resolve(context.Background(), g, dir2, nil); err != nil || k.Source != None {
		t.Fatalf("%+v %v", k, err)
	}
	limit(t, ample)
	saveIdentity(t, dir2, "")
	g.hang.Store(false)
	close(g.release)
	<-g.done
	if k, err := Resolve(context.Background(), g, dir2, nil); err != nil || k.Source != None || len(k.Passphrase) != 0 {
		t.Fatalf("%+v %v", k, err)
	}
}

func (l *lateKeyring) Durable() (Store, error) { return lateStore{l}, nil }

type lateStore struct{ *lateKeyring }

func (lateStore) Close() error { return nil }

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
	// Only the keyring that hangs gets a short time: a write that lands after its time is up leaves an entry behind.
	for _, c := range []struct {
		name  string
		f     *fake
		limit time.Duration
	}{
		{"missing", &fake{m: map[string]string{}, getErr: errors.New("no D-Bus"), setErr: errors.New("no D-Bus")}, ample},
		{"write refused", &fake{m: map[string]string{}, setErr: errors.New("locked")}, ample},
		{"read back", &fake{m: map[string]string{}, garble: true}, ample},
		{"hangs", &fake{m: map[string]string{}, slow: time.Second}, 50 * time.Millisecond},
	} {
		name, f := c.name, c.f
		limit(t, c.limit)
		k, err := Resolve(context.Background(), f, t.TempDir(), nil)
		if err != nil || k.Source != None || len(k.Passphrase) != 0 || k.Available {
			t.Errorf("%s: %+v %v", name, k, err)
		}
		if name == "read back" && len(f.m) != 0 {
			t.Error("a key that can't be read back stayed in the keyring")
		}
	}
	if k, err := Resolve(context.Background(), nil, t.TempDir(), nil); err != nil || k.Source != None { // --keyring off
		t.Errorf("no keyring: %+v %v", k, err)
	}
}

// A keyring that isn't known to keep a key across a logout gets none: a new install starts unprotected and says so, and
// protecting on request needs a passphrase. Nothing asks the user anything just because a node starts.
func TestUntrustedKeyringGetsNoKey(t *testing.T) {
	t.Parallel()
	fresh, clean := t.TempDir(), t.TempDir()
	saveIdentity(t, clean, "")
	for name, dir := range map[string]string{"new": fresh, "existing": clean} {
		f := newFake()
		f.untrusted = true
		k, err := Resolve(context.Background(), f, dir, nil)
		if err != nil || k.Source != None || k.Available || len(k.Passphrase) != 0 || len(f.m) != 0 || f.asks != 0 {
			t.Errorf("%s: %+v %v %v, %d calls", name, k, err, f.m, f.asks)
		}
		if _, err := NewKey(context.Background(), f, dir); !errors.Is(err, ErrUnavailable) || len(f.m) != 0 || f.asks != 0 {
			t.Errorf("%s: %v %v", name, err, f.m)
		}
		if _, ok := readID(dir); ok {
			t.Errorf("%s: a key that was never made is recorded", name)
		}
	}
	// An unfinished protect waits for the keyring; it isn't finished with a key from one that may forget it.
	f := newFake()
	key, err := NewKey(context.Background(), f, clean)
	if err != nil {
		t.Fatal(err)
	}
	f.untrusted = true
	if k, err := Resolve(context.Background(), f, clean, nil); err != nil || k.Source != None || f.asks != 0 {
		t.Fatalf("%+v %v", k, err)
	}
	f.untrusted = false
	if k, err := Resolve(context.Background(), f, clean, nil); err != nil || string(k.Passphrase) != string(key) || f.asks != 0 {
		t.Fatalf("%+v %v", k, err)
	}
}

// An install that is encrypted already opens with its key from any keyring, on the list or not.
func TestUntrustedKeyringStillOpens(t *testing.T) {
	t.Parallel()
	f, dir := newFake(), t.TempDir()
	key, err := NewKey(context.Background(), f, dir)
	if err != nil {
		t.Fatal(err)
	}
	saveIdentity(t, dir, string(key))
	f.untrusted = true
	if k, err := Resolve(context.Background(), f, dir, nil); err != nil || string(k.Passphrase) != string(key) || k.Source != FromKeyring {
		t.Fatalf("%+v %v", k, err)
	}
}

// A locked keyring whose question nobody answers: one question, one time limit for the whole start, and the error that
// lets an app offer the passphrase.
func TestUnansweredQuestion(t *testing.T) { // not parallel: changes timeout
	dir := t.TempDir()
	f := newFake()
	key, err := NewKey(context.Background(), f, dir)
	if err != nil {
		t.Fatal(err)
	}
	saveIdentity(t, dir, string(key))
	limit(t, 300*time.Millisecond)
	abs, _ := filepath.Abs(dir)
	b := &blocked{fake: newFake(), release: make(chan struct{})}
	defer close(b.release)
	b.m[abs] = "remembered"
	start := time.Now()
	_, err = Resolve(context.Background(), b, dir, nil)
	if took := time.Since(start); !errors.Is(err, ErrKeyMissing) || took > 550*time.Millisecond || b.questions.Load() != 1 {
		t.Fatalf("%v after %s, %d questions", err, took, b.questions.Load())
	}
	// The user said no: that is an answer, and the question isn't put again.
	no := newFake()
	no.getErr = errors.New("dismissed")
	if _, err := Resolve(context.Background(), no, dir, nil); !errors.Is(err, ErrKeyMissing) || no.asks != 1 {
		t.Fatalf("%v, %d questions", err, no.asks)
	}
	// The program is told to stop meanwhile: at once, and not by starting in some other way.
	fresh := t.TempDir()
	for _, d := range []string{dir, fresh} {
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(20*time.Millisecond, cancel)
		start = time.Now()
		if k, err := Resolve(ctx, b, d, nil); !errors.Is(err, context.Canceled) || k.Source != "" || time.Since(start) > 200*time.Millisecond {
			t.Fatalf("%+v %v after %s", k, err, time.Since(start))
		}
	}
	if entries, _ := os.ReadDir(fresh); len(entries) != 0 {
		t.Fatalf("left behind: %v", entries)
	}
}

// blocked waits for an answer that doesn't come.
type blocked struct {
	*fake
	release   chan struct{}
	questions atomic.Int32
}

func (b *blocked) Get(string) (string, error) {
	b.questions.Add(1)
	<-b.release
	return "", ErrNotFound
}

func (b *blocked) Durable() (Store, error) { <-b.release; return nil, ErrUnavailable }

// An entry that a cut off protect left behind, when the identity was then encrypted with the user's passphrase,
// doesn't shut out the passphrase that was remembered. Only a key that opens the identity is used.
func TestStaleEntry(t *testing.T) {
	t.Parallel()
	f, dir := newFake(), t.TempDir()
	if _, err := NewKey(context.Background(), f, dir); err != nil {
		t.Fatal(err)
	}
	saveIdentity(t, dir, "the user's own")
	if _, err := Resolve(context.Background(), f, dir, nil); !errors.Is(err, ErrKeyMissing) { // and never a key that doesn't fit
		t.Fatalf("%v", err)
	}
	if err := Remember(context.Background(), f, dir, []byte("the user's own")); err != nil {
		t.Fatal(err)
	}
	if k, err := Resolve(context.Background(), f, dir, nil); err != nil || string(k.Passphrase) != "the user's own" || k.Source != FromKeyring {
		t.Fatalf("%+v %v", k, err)
	}
	// The other way round: an old remembered passphrase next to the key that fits.
	f, dir = newFake(), t.TempDir()
	key, err := NewKey(context.Background(), f, dir)
	if err != nil {
		t.Fatal(err)
	}
	saveIdentity(t, dir, string(key))
	if err := Remember(context.Background(), f, dir, []byte("old")); err != nil {
		t.Fatal(err)
	}
	if k, err := Resolve(context.Background(), f, dir, nil); err != nil || string(k.Passphrase) != string(key) {
		t.Fatalf("%+v %v", k, err)
	}
}

// An existing unprotected install is never changed by itself.
func TestExistingInstallIsLeftAlone(t *testing.T) {
	t.Parallel()
	f, dir := newFake(), t.TempDir()
	saveIdentity(t, dir, "")
	k, err := Resolve(context.Background(), f, dir, nil)
	if err != nil || k.Source != None || len(k.Passphrase) != 0 || !k.Available || f.sets != 0 {
		t.Fatalf("%+v %v, %d writes", k, err, f.sets)
	}
}

func TestExplicitPassphraseWins(t *testing.T) {
	t.Parallel()
	f, dir := newFake(), t.TempDir()
	k, err := Resolve(context.Background(), f, dir, []byte("long sentence"))
	if err != nil || k.Source != FromPassphrase || string(k.Passphrase) != "long sentence" || f.sets != 0 {
		t.Fatalf("%+v %v", k, err)
	}
}

// A protected install whose key is gone doesn't start, and says what helps.
func TestKeyMissing(t *testing.T) { // not parallel: changes timeout
	limit(t, 50*time.Millisecond)
	dir := t.TempDir()
	saveIdentity(t, dir, "secret")
	before, _ := os.ReadFile(filepath.Join(dir, "identity.cbor")) //nolint:gosec // test file
	for name, kr := range map[string]Keyring{
		"lost": newFake(), "locked": &fake{getErr: errors.New("locked")}, "hangs": &fake{slow: time.Second}, "none": nil,
	} {
		_, err := Resolve(context.Background(), kr, dir, nil)
		if !errors.Is(err, ErrKeyMissing) || !strings.Contains(err.Error(), "backup") || !strings.Contains(err.Error(), "passphrase") {
			t.Errorf("%s: %v", name, err)
		}
	}
	after, _ := os.ReadFile(filepath.Join(dir, "identity.cbor")) //nolint:gosec // test file
	if string(before) != string(after) {
		t.Fatal("the identity file changed")
	}
	limit(t, ample)
	f := newFake()
	abs, _ := filepath.Abs(dir)
	f.m[abs] = "secret"
	if k, err := Resolve(context.Background(), f, dir, nil); err != nil || string(k.Passphrase) != "secret" || k.Source != FromKeyring {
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
		if _, err := Resolve(context.Background(), f, dir, nil); !errors.Is(err, ErrIdentityMissing) || f.sets != 0 {
			t.Fatalf("%s: %v, %d writes", name, err, f.sets)
		}
		if _, err := Resolve(context.Background(), f, dir, []byte("given")); !errors.Is(err, ErrIdentityMissing) {
			t.Fatalf("%s with a passphrase: %v", name, err)
		}
	}
}

// Forgetting a key that Beluga made would lock the user out: nobody else knows it.
func TestForget(t *testing.T) {
	t.Parallel()
	f, dir := newFake(), t.TempDir()
	k, err := Resolve(context.Background(), f, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	saveIdentity(t, dir, string(k.Passphrase))
	if err := Forget(context.Background(), f, dir); !errors.Is(err, ErrOnlyCopy) || f.forgets != 0 {
		t.Fatalf("%v", err)
	}
	plain := t.TempDir()
	saveIdentity(t, plain, "the user's own")
	if err := Remember(context.Background(), f, plain, []byte("the user's own")); err != nil {
		t.Fatal(err)
	}
	if k, err := Resolve(context.Background(), f, plain, nil); err != nil || string(k.Passphrase) != "the user's own" {
		t.Fatalf("%v", err)
	}
	if err := Forget(context.Background(), f, plain); err != nil || f.forgets != 1 {
		t.Fatalf("%v", err)
	}
	if err := Forget(context.Background(), f, plain); err != nil { // already gone
		t.Fatal(err)
	}
}

// Only an ID that Beluga made names a key: not another program's or another folder's entry, however keyring.id got there.
func TestForeignIDIsNotUsed(t *testing.T) {
	t.Parallel()
	made := "beluga-" + strings.Repeat("a", 32)
	for _, id := range []string{"other program", "", "/home/ana/.beluga", made + "\n", "x" + made, strings.ToUpper(made)} {
		f, dir := newFake(), t.TempDir()
		f.m[id] = "its passphrase"
		saveIdentity(t, dir, "its passphrase")
		writeIDFile(t, dir, id)
		if k, err := Resolve(context.Background(), f, dir, nil); !errors.Is(err, ErrKeyMissing) {
			t.Fatalf("%q: %+v %v", id, k, err)
		}
	}
	f, dir := newFake(), t.TempDir() // and a right one does
	f.m[made] = "its passphrase"
	saveIdentity(t, dir, "its passphrase")
	writeIDFile(t, dir, made)
	if k, err := Resolve(context.Background(), f, dir, nil); err != nil || k.Source != FromKeyring {
		t.Fatalf("%+v %v", k, err)
	}
}

func writeIDFile(t *testing.T, dir, id string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, idFile), []byte(id), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A first start that was cut off before the identity, whose key can't be read now: the node starts unprotected without
// making a second key, and the record goes. It would look like an unfinished identity.protect once the key can be read.
func TestUnreadableKeyOfACutOffStart(t *testing.T) {
	t.Parallel()
	f, dir := newFake(), t.TempDir()
	if _, err := NewKey(context.Background(), f, dir); err != nil {
		t.Fatal(err)
	}
	f.getErr = errors.New("not now")
	if k, err := Resolve(context.Background(), f, dir, nil); err != nil || k.Source != None || f.sets != 1 {
		t.Fatalf("%+v %v, %d sets", k, err, f.sets)
	}
	saveIdentity(t, dir, "") // what the node does next
	f.getErr = nil
	if k, err := Resolve(context.Background(), f, dir, nil); err != nil || k.Source != None || len(k.Passphrase) != 0 {
		t.Fatalf("%+v %v", k, err)
	}
}

// An empty entry is no key: nothing is "protected" with an empty passphrase.
func TestEmptyEntryIsNoKey(t *testing.T) {
	t.Parallel()
	f, dir := newFake(), t.TempDir()
	if _, err := NewKey(context.Background(), f, dir); err != nil {
		t.Fatal(err)
	}
	f.m[f.lastData] = ""
	if k, err := Resolve(context.Background(), f, dir, nil); err != nil || len(k.Passphrase) < 32 || k.Source != FromKeyring {
		t.Fatalf("%+v %v", k, err)
	}
}

// The record must be on the disk before a key is stored for it: if that fails, there is no key.
func TestRecordIsSynced(t *testing.T) { // not parallel: changes syncFile
	defer func(f func(*os.File) error) { syncFile = f }(syncFile)
	syncFile = func(*os.File) error { return errors.New("disk") }
	f, dir := newFake(), t.TempDir()
	if k, err := Resolve(context.Background(), f, dir, nil); err != nil || k.Source != None || f.sets != 0 {
		t.Fatalf("%+v %v, %d sets", k, err, f.sets)
	}
	if des, err := os.ReadDir(dir); err != nil || len(des) != 0 {
		t.Fatalf("left %v %v", des, err)
	}
}

// What a crash left of a record that was being written goes with the next one: it holds no key, and none was made for it.
// A young one may be another process's; anything else in the folder may be somebody's.
func TestOldTempRecordsGo(t *testing.T) {
	t.Parallel()
	dir, id := t.TempDir(), "beluga-"+strings.Repeat("b", 32)
	keep := map[string]string{".keyring-young": id, ".keyring-other": "something", ".identity-1": id, "keyring-2": id}
	for name, text := range keep {
		writeOld(t, dir, name, text)
	}
	if err := os.Chtimes(filepath.Join(dir, ".keyring-young"), time.Now(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, ".keyring-dir"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeOld(t, dir, ".keyring-1", id)
	writeOld(t, dir, ".keyring-2", "") // stopped before it was written
	if _, err := NewKey(context.Background(), newFake(), dir); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{
		".keyring-1": false, ".keyring-2": false, ".keyring-young": true, ".keyring-other": true,
		".identity-1": true, "keyring-2": true, ".keyring-dir": true, idFile: true,
	} {
		if _, err := os.Lstat(filepath.Join(dir, name)); (err == nil) != want {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func writeOld(t *testing.T, dir, name, text string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
}
