package node

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// QA M5: a second node on the same data folder doesn't start; the folder is free again once the first one closed.
func TestOneNodePerDataDir(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, err := New(Config{DataDir: dir, Listen: loopback})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := New(Config{DataDir: dir, Listen: loopback}); !errors.Is(err, ErrInUse) {
		t.Fatalf("second node: %v", err)
	}
	if a.Info()["short"] == "" {
		t.Fatal("the first node was disturbed")
	}
	_ = a.Close()
	b, err := New(Config{DataDir: dir, Listen: loopback})
	if err != nil {
		t.Fatal(err)
	}
	_ = b.Close()
	// A node that can't start releases the folder too.
	if _, err := New(Config{DataDir: dir, Listen: []string{"not an address"}}); err == nil {
		t.Fatal("bad listen address accepted")
	}
	c, err := New(Config{DataDir: dir, Listen: loopback})
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
}

// QA M7: parts of transfers that a crash cut off are removed at the next start, and nothing else is.
func TestSweepParts(t *testing.T) {
	t.Parallel()
	const part = ".0123456789abcdef.part"
	old := time.Now().Add(-2 * time.Hour)
	write := func(dir, name string, at time.Time) string {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
		return p
	}
	exists := func(p string) bool { _, err := os.Lstat(p); return err == nil }

	// In the node's own folder nobody else writes: every part goes, however new.
	dir := t.TempDir()
	own := filepath.Join(dir, "downloads")
	gone := write(own, part, time.Now())
	kept := []string{
		write(own, "mine.part", old), write(own, ".0123456789abcde.part", old), write(own, ".0123456789ABCDEF.part", old),
		write(own, "0123456789abcdef.part", old), write(own, ".0123456789abcdef.part.txt", old),
	}
	sub := filepath.Join(own, ".fedcba9876543210.part")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	n, err := New(Config{DataDir: dir, Listen: loopback})
	if err != nil {
		t.Fatal(err)
	}
	_ = n.Close()
	if exists(gone) {
		t.Error("an old part was kept")
	}
	for _, p := range append(kept, sub) {
		if !exists(p) {
			t.Errorf("%s was removed", filepath.Base(p))
		}
	}

	// A shared downloads folder may hold another node's running transfer: only parts untouched for an hour go.
	shared := t.TempDir()
	stale, running := write(shared, part, old), write(shared, ".fedcba9876543210.part", time.Now())
	if n, err = New(Config{DataDir: t.TempDir(), Listen: loopback, Downloads: shared}); err != nil {
		t.Fatal(err)
	}
	_ = n.Close()
	if exists(stale) || !exists(running) {
		t.Fatalf("stale kept: %v, running removed: %v", exists(stale), !exists(running))
	}
}
