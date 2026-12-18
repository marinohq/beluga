//go:build unix

package keyring

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A record that is no small file must not hang the start, or fill the memory.
func TestRecordThatIsNoFile(t *testing.T) {
	t.Parallel()
	for name, place := range map[string]func(path string) error{
		"pipe":   func(p string) error { return syscall.Mkfifo(p, 0o600) },
		"device": func(p string) error { return os.Symlink("/dev/zero", p) },
		"folder": func(p string) error { return os.Mkdir(p, 0o700) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			saveIdentity(t, dir, "its passphrase")
			if err := place(filepath.Join(dir, idFile)); err != nil {
				t.Fatal(err)
			}
			done := inBackground(func() error { _, err := Resolve(context.Background(), newFake(), dir, nil); return err })
			select {
			case err := <-done:
				if !errors.Is(err, ErrKeyMissing) {
					t.Fatalf("%v", err)
				}
			case <-time.After(time.Minute): // a ceiling for a hang, not a speed limit: busy CI machines are slow
				t.Fatal("hangs")
			}
		})
	}
}

func inBackground(f func() error) <-chan error {
	ch := make(chan error, 1)
	go func() { ch <- f() }()
	return ch
}
