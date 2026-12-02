//go:build unix

package api

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// The socket is 0600.
func TestListenPrivateMode(t *testing.T) {
	dir := shortTemp(t)
	sock := filepath.Join(dir, "api.sock")
	ln, err := listenPrivate(t.Context(), sock)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	fi, err := os.Stat(sock)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("socket mode %v, want 0600", fi.Mode().Perm())
	}
}

// Folders made while sockets are bound stay usable. With the umask changed for the bind (it is the whole process's),
// some got no x bit: CI run 46900086033, TestRetryFileGoneCode.
func TestListenPrivateDuringMkdir(t *testing.T) {
	dir := shortTemp(t)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := range 300 {
			sock := filepath.Join(dir, fmt.Sprintf("%d.sock", i))
			if ln, err := listenPrivate(t.Context(), sock); err == nil {
				_ = ln.Close()
			}
		}
	}()
	for {
		select {
		case <-done:
			return
		default:
		}
		d, err := os.MkdirTemp(dir, "m")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(d, "inner"), 0o700); err != nil {
			t.Fatalf("a folder made during a bind is unusable: %v", err)
		}
	}
}

func TestListenPrivateRefusesAnOpenFolder(t *testing.T) {
	t.Parallel()
	dir := shortTemp(t)
	if err := os.Chmod(dir, 0o755); err != nil { //nolint:gosec // the point of the test
		t.Fatal(err)
	}
	if ln, err := listenPrivate(t.Context(), filepath.Join(dir, "api.sock")); err == nil {
		_ = ln.Close()
		t.Fatal("bound a socket in a folder others can enter")
	}
}
