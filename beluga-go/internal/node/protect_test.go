package node

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/identity"
	"github.com/marinohq/beluga/beluga-go/internal/keyring"
)

// memKeyring is a keyring in memory; broken makes every call fail, untrusted keeps it from taking new keys.
type memKeyring struct {
	m         map[string]string
	broken    bool
	untrusted bool
}

func (k *memKeyring) Durable() (keyring.Store, error) {
	if k.broken || k.untrusted {
		return nil, keyring.ErrUnavailable
	}
	return k, nil
}

func (k *memKeyring) Close() error { return nil }

func (k *memKeyring) Get(a string) (string, error) {
	if k.broken {
		return "", errors.New("no keyring")
	}
	if v, ok := k.m[a]; ok {
		return v, nil
	}
	return "", keyring.ErrNotFound
}

func (k *memKeyring) Set(a, v string) error {
	if k.broken {
		return errors.New("no keyring")
	}
	k.m[a] = v
	return nil
}

func (k *memKeyring) Delete(a string) error { delete(k.m, a); return nil }

// open starts a node in dir the way belugad does.
func open(t *testing.T, dir string, kr keyring.Keyring, pass string) (*Node, error) {
	t.Helper()
	k, err := keyring.Resolve(context.Background(), kr, dir, []byte(pass))
	if err != nil {
		return nil, err
	}
	return New(Config{DataDir: dir, Listen: loopback, Passphrase: k.Passphrase, Protection: k.Source, Keyring: kr, KeyringAvailable: k.Available})
}

func state(t *testing.T, n *Node) (protection any, available any) {
	t.Helper()
	i := n.Info()
	return i["protection"], i["keyring_available"]
}

func TestNewNodeIsProtectedByKeyring(t *testing.T) {
	t.Parallel()
	dir, kr := t.TempDir(), &memKeyring{m: map[string]string{}}
	n, err := open(t, dir, kr, "")
	if err != nil {
		t.Fatal(err)
	}
	if p, a := state(t, n); p != "keyring" || a != true {
		t.Fatalf("%v %v", p, a)
	}
	short := identityShort(n)
	_ = n.Close()
	if v, _ := identity.FileVersionOf(readFile(t, filepath.Join(dir, "identity.cbor"))); v != identity.FileVersionEncrypted {
		t.Fatalf("identity file version %d", v)
	}
	n, err = open(t, dir, kr, "") // the next start
	if err != nil || identityShort(n) != short {
		t.Fatalf("%v", err)
	}
	_ = n.Close()
	kr.m = map[string]string{} // the entry is lost
	before := readFile(t, filepath.Join(dir, "identity.cbor"))
	if _, err := open(t, dir, kr, ""); !errors.Is(err, keyring.ErrKeyMissing) {
		t.Fatalf("%v", err)
	}
	if string(before) != string(readFile(t, filepath.Join(dir, "identity.cbor"))) {
		t.Fatal("a new identity replaced the old one")
	}
}

func TestProtectExistingNode(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir, kr := t.TempDir(), &memKeyring{m: map[string]string{}}
	old, err := New(Config{DataDir: dir, Listen: loopback}) // an install from before
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.SetName("Sam"); err != nil {
		t.Fatal(err)
	}
	short := identityShort(old)
	_ = old.Close()
	n, err := open(t, dir, kr, "")
	if err != nil {
		t.Fatal(err)
	}
	if p, a := state(t, n); p != "none" || a != true || len(kr.m) != 0 {
		t.Fatalf("changed by itself: %v %v %v", p, a, kr.m)
	}
	res, err := n.Protect(ctx, "")
	if err != nil || res["protection"] != "keyring" || len(kr.m) != 1 {
		t.Fatalf("%v %v", res, err)
	}
	if p, _ := state(t, n); p != "keyring" {
		t.Fatalf("%v", p)
	}
	if _, err := n.Protect(ctx, ""); err == nil {
		t.Fatal("protected twice")
	}
	_ = n.Close()
	n, err = open(t, dir, kr, "")
	if err != nil || identityShort(n) != short || n.store.ProfileName() != "Sam" {
		t.Fatalf("%v", err)
	}
	_ = n.Close()
	if _, err := New(Config{DataDir: dir, Listen: loopback}); !errors.Is(err, identity.ErrPassphrase) {
		t.Fatalf("opened without the key: %v", err)
	}
}

func TestProtectWithPassphrase(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir, kr := t.TempDir(), &memKeyring{broken: true, m: map[string]string{}}
	n, err := open(t, dir, kr, "") // no keyring here: starts all the same
	if err != nil {
		t.Fatal(err)
	}
	if p, a := state(t, n); p != "none" || a != false {
		t.Fatalf("%v %v", p, a)
	}
	for _, bad := range []string{"", "short"} {
		if _, err := n.Protect(ctx, bad); !errors.Is(err, ErrUser) {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	if _, err := n.Protect(ctx, ""); !errors.Is(err, ErrNoKeyring) {
		t.Fatalf("%v", err)
	}
	if v, _ := identity.FileVersionOf(readFile(t, filepath.Join(dir, "identity.cbor"))); v != identity.FileVersion {
		t.Fatal("a refused protect changed the file")
	}
	if res, err := n.Protect(ctx, "eight or more"); err != nil || res["protection"] != "passphrase" {
		t.Fatalf("%v %v", res, err)
	}
	_ = n.Close()
	if _, err := open(t, dir, kr, ""); !errors.Is(err, keyring.ErrKeyMissing) {
		t.Fatalf("%v", err)
	}
	if n, err = open(t, dir, kr, "eight or more"); err != nil {
		t.Fatal(err)
	}
	if p, _ := state(t, n); p != "passphrase" {
		t.Fatalf("%v", p)
	}
	_ = n.Close()
}

// A keyring that may forget the key: a new node says it isn't protected, and protecting it takes a passphrase.
func TestUntrustedKeyring(t *testing.T) {
	t.Parallel()
	dir, kr := t.TempDir(), &memKeyring{m: map[string]string{}, untrusted: true}
	n, err := open(t, dir, kr, "")
	if err != nil {
		t.Fatal(err)
	}
	if p, a := state(t, n); p != "none" || a != false {
		t.Fatalf("%v %v", p, a)
	}
	if _, err := n.Protect(context.Background(), ""); !errors.Is(err, ErrNoKeyring) || len(kr.m) != 0 {
		t.Fatalf("%v %v", err, kr.m)
	}
	if v, _ := identity.FileVersionOf(readFile(t, filepath.Join(dir, "identity.cbor"))); v != identity.FileVersion {
		t.Fatal("encrypted with a key that may be lost")
	}
	if res, err := n.Protect(context.Background(), "eight or more"); err != nil || res["protection"] != "passphrase" {
		t.Fatalf("%v %v", res, err)
	}
	_ = n.Close()

	dir, kr = t.TempDir(), &memKeyring{m: map[string]string{}} // protected before the keyring was replaced by another
	if n, err = open(t, dir, kr, ""); err != nil {
		t.Fatal(err)
	}
	_ = n.Close()
	kr.untrusted = true
	if n, err = open(t, dir, kr, ""); err != nil {
		t.Fatal(err)
	}
	if p, _ := state(t, n); p != "keyring" {
		t.Fatalf("%v", p)
	}
	_ = n.Close()
}

// While the keyring doesn't answer, the node does.
func TestInfoDuringProtect(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	slow := &slowKeyring{memKeyring: &memKeyring{m: map[string]string{}}, asked: make(chan struct{}), release: make(chan struct{})}
	n, err := New(Config{DataDir: dir, Listen: loopback, Protection: keyring.None, Keyring: slow, KeyringAvailable: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = n.Close() }()
	done := make(chan error, 1)
	go func() { _, err := n.Protect(context.Background(), ""); done <- err }()
	<-slow.asked
	info := make(chan any, 1)
	go func() { info <- n.Info()["protection"] }()
	select {
	case p := <-info:
		if p != "none" {
			t.Fatalf("%v before it is", p)
		}
	case <-time.After(patience): // the keyring answers only after release below: info returning at all is the proof
		t.Fatal("node.info waits for the keyring")
	}
	close(slow.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if p, _ := state(t, n); p != "keyring" {
		t.Fatalf("%v", p)
	}
}

// slowKeyring answers when it is released.
type slowKeyring struct {
	*memKeyring
	asked, release chan struct{}
}

func (k *slowKeyring) Durable() (keyring.Store, error) {
	close(k.asked)
	<-k.release
	return k.memKeyring.Durable()
}

// A passphrase of the user's own takes the place of a key that was made and not used here. A copy of the folder has
// the same record, and its data may need that key: the entry stays.
func TestProtectWithPassphraseKeepsTheKeyOfACopy(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, kr := t.TempDir(), &memKeyring{m: map[string]string{}}
	old, err := New(Config{DataDir: a, Listen: loopback}) // clear
	if err != nil {
		t.Fatal(err)
	}
	_ = old.Close()
	b := t.TempDir()
	if err := os.CopyFS(b, os.DirFS(a)); err != nil {
		t.Fatal(err)
	}
	n, err := open(t, a, kr, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := n.Protect(ctx, ""); err != nil {
		t.Fatal(err)
	}
	_ = n.Close()
	if err := os.WriteFile(filepath.Join(b, "keyring.id"), readFile(t, filepath.Join(a, "keyring.id")), 0o600); err != nil {
		t.Fatal(err)
	}
	kr.untrusted = true // locked: b starts in the clear
	m, err := open(t, b, kr, "")
	if err != nil {
		t.Fatal(err)
	}
	kr.untrusted = false
	if _, err := m.Protect(ctx, "eight or more"); err != nil {
		t.Fatal(err)
	}
	_ = m.Close()
	if _, err := os.Stat(filepath.Join(b, "keyring.id")); err == nil {
		t.Fatal("still recorded in the folder that doesn't use it")
	}
	if n, err = open(t, a, kr, ""); err != nil {
		t.Fatalf("the other folder lost its key: %v", err)
	}
	_ = n.Close()
}

// A failed write leaves the node unprotected and the keyring as it was.
func TestProtectFailureChangesNothing(t *testing.T) {
	t.Parallel()
	dir, kr := t.TempDir(), &memKeyring{m: map[string]string{}}
	n, err := New(Config{DataDir: dir, Listen: loopback, Protection: keyring.None, Keyring: kr, KeyringAvailable: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = n.Close() }()
	n.cfg.DataDir = filepath.Join(dir, "beluga.db", "x") // nothing can be written there
	if _, err := n.Protect(context.Background(), ""); err == nil {
		t.Fatal("protected a folder that isn't there")
	}
	if p, _ := state(t, n); p != "none" || len(kr.m) != 0 {
		t.Fatalf("%v %v", p, kr.m)
	}
}

// The identity file can't be replaced: the key made for it is taken out again, and the node stays as it was.
func TestProtectDropsAnUnusedKey(t *testing.T) {
	t.Parallel()
	dir, kr := t.TempDir(), &memKeyring{m: map[string]string{}}
	n, err := New(Config{DataDir: dir, Listen: loopback, Protection: keyring.None, Keyring: kr, KeyringAvailable: true})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "identity.cbor")
	if err := os.Rename(path, path+".kept"); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(path, "x"), 0o700); err != nil { // a rename onto it fails
		t.Fatal(err)
	}
	if _, err := n.Protect(context.Background(), ""); err == nil || len(kr.m) != 0 {
		t.Fatalf("%v %v", err, kr.m)
	}
	if _, err := os.Stat(filepath.Join(dir, "keyring.id")); err == nil {
		t.Fatal("the failed try is still recorded")
	}
	_ = n.Close()
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".kept", path); err != nil {
		t.Fatal(err)
	}
	if n, err = open(t, dir, kr, ""); err != nil {
		t.Fatal(err)
	}
	if p, _ := state(t, n); p != "none" {
		t.Fatalf("%v", p)
	}
	_ = n.Close()
}

// Protecting was cut off after the key was stored: the next start finishes it.
func TestProtectIsFinishedAtTheNextStart(t *testing.T) {
	t.Parallel()
	dir, kr := t.TempDir(), &memKeyring{m: map[string]string{}}
	n, err := New(Config{DataDir: dir, Listen: loopback})
	if err != nil {
		t.Fatal(err)
	}
	short := identityShort(n)
	_ = n.Close()
	if _, err := keyring.NewKey(context.Background(), kr, dir); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if n, err = open(t, dir, kr, ""); err != nil {
			t.Fatal(err)
		}
		if p, _ := state(t, n); p != "keyring" || identityShort(n) != short {
			t.Fatalf("%v", p)
		}
		_ = n.Close()
	}
	if v, _ := identity.FileVersionOf(readFile(t, filepath.Join(dir, "identity.cbor"))); v != identity.FileVersionEncrypted {
		t.Fatal("still in the clear")
	}
}

// Without its identity file, a data folder isn't given a new identity.
func TestIdentityFileMissing(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	n, err := New(Config{DataDir: dir, Listen: loopback})
	if err != nil {
		t.Fatal(err)
	}
	_ = n.Close()
	path := filepath.Join(dir, "identity.cbor")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := New(Config{DataDir: dir, Listen: loopback}); !errors.Is(err, keyring.ErrIdentityMissing) {
		t.Fatalf("%v", err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("a new identity was written over the old data")
	}
}

// A backup of a node protected by one computer's keyring restores on another computer, with its own keyring or none.
func TestBackupRestoresWithoutTheOldKeyring(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	n, err := open(t, t.TempDir(), &memKeyring{m: map[string]string{}}, "")
	if err != nil {
		t.Fatal(err)
	}
	if n.Info()["backup_made"] != false {
		t.Fatal("backup_made before any backup")
	}
	file := filepath.Join(t.TempDir(), "b.beluga")
	out, err := n.ExportBackup(ctx, file)
	if err != nil || n.Info()["backup_made"] != true {
		t.Fatalf("%v %v", err, n.Info()["backup_made"])
	}
	short := identityShort(n)
	_ = n.Close()
	for name, kr := range map[string]*memKeyring{
		"another keyring": {m: map[string]string{}}, "none": {broken: true},
	} {
		dir := t.TempDir()
		k, err := keyring.Resolve(context.Background(), kr, dir, nil)
		if err != nil {
			t.Fatal(name, err)
		}
		if _, _, err := Restore(ctx, dir, k.Passphrase, readFile(t, file), out["recovery_code"].(string)); err != nil {
			t.Fatal(name, err)
		}
		m, err := open(t, dir, kr, "")
		if err != nil || identityShort(m) != short {
			t.Fatal(name, err)
		}
		_ = m.Close()
	}
}
