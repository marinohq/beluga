package filex

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"

	"lukechampine.com/blake3"

	"github.com/marinohq/beluga/beluga-go/internal/wire"
)

type sendResult struct {
	offer *wire.FileOffer
	err   error
}

// transfer runs one file from a sender to ReceiveOffer over a pipe; like the node, it drops the connection when the
// receiver fails.
func transfer(t *testing.T, dest string, progress Progress, keep func(string) error) (string, sendResult, error) {
	t.Helper()
	src := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(src, []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	a, b := net.Pipe()
	sent := make(chan sendResult, 1)
	go func() {
		offer, err := SendFile(a, src, nil)
		_ = a.Close()
		sent <- sendResult{offer, err}
	}()
	env, err := wire.ReadMessage(b)
	if err != nil {
		t.Fatal(err)
	}
	offer, err := wire.Expect[wire.FileOffer](env)
	if err != nil {
		t.Fatal(err)
	}
	path, _, err := ReceiveOffer(b, offer, dest, 1<<20, progress, keep)
	_ = b.Close()
	return path, <-sent, err
}

func empty(t *testing.T, dir string) {
	t.Helper()
	if des, _ := os.ReadDir(dir); len(des) != 0 {
		t.Fatalf("left behind: %v", des)
	}
}

// QA H3: the sender hears FILE_DONE only after the file has its name and the caller has kept it.
func TestDoneAfterSaveAndKeep(t *testing.T) {
	t.Parallel()
	dest := t.TempDir()
	kept := ""
	path, sent, err := transfer(t, dest, nil, func(p string) error {
		if b, err := os.ReadFile(p); err != nil || string(b) != "keep me" { //nolint:gosec // test temp file
			t.Errorf("kept before it was saved: %q %v", b, err)
		}
		kept = p
		return nil
	})
	if err != nil || sent.err != nil || kept != path || filepath.Base(path) != "notes.txt" {
		t.Fatalf("%q %q %v %v", path, kept, err, sent.err)
	}
}

// A file that can't be recorded isn't done, and leaves nothing on disk: the sender sends it again.
func TestNoDoneWhenKeepFails(t *testing.T) {
	t.Parallel()
	dest := t.TempDir()
	_, sent, err := transfer(t, dest, nil, func(string) error { return errors.New("disk full") })
	if err == nil || sent.err == nil {
		t.Fatalf("receiver %v, sender %v", err, sent.err)
	}
	empty(t, dest)
}

// A file that can't be saved isn't done.
func TestNoDoneWhenSaveFails(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	dest := filepath.Join(root, "downloads")
	if err := os.Mkdir(dest, 0o700); err != nil {
		t.Fatal(err)
	}
	moved := func(uint64, uint64) { _ = os.Rename(dest, filepath.Join(root, "moved")) }
	_, sent, err := transfer(t, dest, moved, nil)
	if err == nil || sent.err == nil {
		t.Fatalf("receiver %v, sender %v", err, sent.err)
	}
}

// The file was saved and kept, but the sender left before hearing it: the caller is told so, and the file stays.
func TestDoneNotHeard(t *testing.T) {
	t.Parallel()
	dest := t.TempDir()
	a, b := net.Pipe()
	offer := &wire.FileOffer{FileID: make([]byte, wire.IDLen), Name: "empty", ChunkSize: wire.DefaultChunk, BLAKE3: emptyHash()}
	go func() { _, _ = wire.ReadMessage(a) }() // FILE_ACCEPT; an empty file has no chunks
	path, _, err := ReceiveOffer(b, offer, dest, 1<<20, nil, func(string) error { return a.Close() })
	if !errors.Is(err, ErrDoneNotSent) {
		t.Fatalf("error %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

// AlreadyHave answers a file that is already here without pulling it again.
func TestAlreadyHave(t *testing.T) {
	t.Parallel()
	src := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(src, []byte("again"), 0o600); err != nil {
		t.Fatal(err)
	}
	a, b := net.Pipe()
	sent := make(chan sendResult, 1)
	go func() {
		offer, err := SendFile(a, src, func(uint64, uint64) { t.Error("pulled again") })
		sent <- sendResult{offer, err}
	}()
	env, err := wire.ReadMessage(b)
	if err != nil {
		t.Fatal(err)
	}
	offer, err := wire.Expect[wire.FileOffer](env)
	if err != nil {
		t.Fatal(err)
	}
	if err := AlreadyHave(b, offer); err != nil {
		t.Fatal(err)
	}
	if r := <-sent; r.err != nil {
		t.Fatal(r.err)
	}
}

func emptyHash() []byte { h := blake3.Sum256(nil); return h[:] }
