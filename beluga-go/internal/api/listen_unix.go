//go:build unix

package api

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"syscall"
)

// listenPrivate creates the socket with mode 0600. Between bind and chmod the socket has the umask's mode, so its folder
// must be private (this user's, no access for others, as node.New makes the data directory): then nobody else can reach
// it in that moment. The umask itself is never changed: it belongs to the whole process, and a folder another goroutine
// made meanwhile would get no x bit.
func listenPrivate(ctx context.Context, path string) (net.Listener, error) {
	if err := privateDir(filepath.Dir(path)); err != nil {
		return nil, err
	}
	ln, err := (&net.ListenConfig{}).Listen(ctx, "unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = ln.Close()
		return nil, err
	}
	return ln, nil
}

func privateDir(dir string) error {
	fi, err := os.Stat(dir)
	if err != nil {
		return err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return errors.New("socket folder: no owner")
	}
	if !fi.IsDir() || fi.Mode().Perm()&0o077 != 0 || int(st.Uid) != os.Getuid() {
		return fmt.Errorf("socket folder %s must be this user's alone (mode 0700)", dir)
	}
	return nil
}
