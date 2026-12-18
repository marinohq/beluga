//go:build unix

package node

import (
	"testing"

	"golang.org/x/sys/unix"
)

// A child forked while the node runs holds a copy of the lock file until it execs (or forever, if it never does).
// Closing the node still frees the folder at once. Dup makes the same copy a fork would, without a fork.
func TestClosedLockIsFreeWhileACopyIsOpen(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	l, err := LockDataDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	child, err := unix.Dup(int(l.(dataLock).f.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = unix.Close(child) }()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	l2, err := LockDataDir(dir)
	if err != nil {
		t.Fatalf("the folder is still taken after Close: %v", err)
	}
	_ = l2.Close()
}
