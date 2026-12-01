package identity

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

var fastKDF = KDFParams{Passes: 1, MemoryKiB: 8 << 10, Lanes: 1}

// Protecting an identity replaces the clear file only after the encrypted one was written and opened again. A crash at
// any step leaves a file that opens as the same identity.
func TestSaveEncryptedSurvivesACrashAtEachStep(t *testing.T) {
	id, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	pass := []byte("key")
	for _, at := range []string{"created", "written", "verified", "replaced"} {
		path := filepath.Join(t.TempDir(), "identity.cbor")
		if err := id.Save(path); err != nil {
			t.Fatal(err)
		}
		clearFile, _ := os.ReadFile(path) //nolint:gosec // test file
		reached := false
		crash = func(step string) {
			if step == at {
				reached = true
				panic("crash") // nothing after this runs, as when the machine stops
			}
		}
		func() {
			defer func() { _ = recover() }()
			_ = id.SaveEncrypted(path, pass, fastKDF)
		}()
		crash = func(string) {}
		if !reached {
			t.Fatalf("no step %q", at)
		}
		now, err := os.ReadFile(path) //nolint:gosec // test file
		if err != nil {
			t.Fatalf("%s: %v", at, err)
		}
		if at != "replaced" && !bytes.Equal(now, clearFile) {
			t.Fatalf("%s: the clear file changed before the encrypted one was proven", at)
		}
		got, err := LoadWith(path, pass)
		if err != nil || !bytes.Equal(got.PublicKey(), id.PublicKey()) {
			t.Fatalf("%s: %v", at, err)
		}
		if err := id.SaveEncrypted(path, pass, fastKDF); err != nil { // and it can simply be tried again
			t.Fatal(err)
		}
		if v, _ := FileVersionOf(must(os.ReadFile(path))); v != FileVersionEncrypted { //nolint:gosec // test file
			t.Fatalf("%s: version %d after the second try", at, v)
		}
	}
}

// An encrypted file that doesn't open again never replaces the one that does.
func TestSaveEncryptedRefusesAnUnreadableFile(t *testing.T) {
	id, _ := Generate()
	path := filepath.Join(t.TempDir(), "identity.cbor")
	if err := id.Save(path); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path) //nolint:gosec // test file
	tmp := ""
	crash = func(step string) {
		if step == "written" { // a disk that stored something else
			ms, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".identity-*"))
			tmp = ms[0]
			b, _ := os.ReadFile(tmp) //nolint:gosec // test file
			b[len(b)-1] ^= 1
			_ = os.WriteFile(tmp, b, 0o600) //nolint:gosec // test file
		}
	}
	defer func() { crash = func(string) {} }()
	if err := id.SaveEncrypted(path, []byte("key"), fastKDF); !errors.Is(err, ErrNotVerified) {
		t.Fatalf("error %v", err)
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(before, after) { //nolint:gosec // test file
		t.Fatal("the identity file changed")
	}
	if _, err := os.Stat(tmp); tmp == "" || err == nil {
		t.Fatal("the bad file was left behind")
	}
}

// Nor does one that opens as somebody else.
func TestSaveEncryptedRefusesAnotherIdentity(t *testing.T) {
	id, _ := Generate()
	other, _ := Generate()
	dir := t.TempDir()
	path, theirs := filepath.Join(dir, "identity.cbor"), filepath.Join(dir, "other.cbor")
	if err := errors.Join(id.Save(path), other.SaveEncrypted(theirs, []byte("key"), fastKDF)); err != nil {
		t.Fatal(err)
	}
	before, b := must(os.ReadFile(path)), must(os.ReadFile(theirs)) //nolint:gosec // test files
	crash = func(step string) {
		if step == "written" {
			ms, _ := filepath.Glob(filepath.Join(dir, ".identity-*"))
			_ = os.WriteFile(ms[0], b, 0o600) //nolint:gosec // test file
		}
	}
	defer func() { crash = func(string) {} }()
	if err := id.SaveEncrypted(path, []byte("key"), fastKDF); !errors.Is(err, ErrNotVerified) {
		t.Fatalf("error %v", err)
	}
	if !bytes.Equal(before, must(os.ReadFile(path))) { //nolint:gosec // test file
		t.Fatal("the identity file changed")
	}
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}
