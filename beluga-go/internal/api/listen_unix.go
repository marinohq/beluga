//go:build unix

package api

import (
	"context"
	"net"
	"os"
	"syscall"
)

// listenPrivate creates the socket with mode 0600: the umask covers the moment between bind and chmod.
func listenPrivate(ctx context.Context, path string) (net.Listener, error) {
	old := syscall.Umask(0o177)
	ln, err := (&net.ListenConfig{}).Listen(ctx, "unix", path)
	syscall.Umask(old)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = ln.Close()
		return nil, err
	}
	return ln, nil
}
