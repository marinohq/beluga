//go:build windows

package api

import (
	"context"
	"net"
)

// listenPrivate creates an AF_UNIX socket (Windows 10 1803 and later). Windows has no umask or socket modes: the
// socket file takes the ACL of its folder, and the default data folder (%LOCALAPPDATA%\Beluga) is the user's own.
func listenPrivate(ctx context.Context, path string) (net.Listener, error) {
	return (&net.ListenConfig{}).Listen(ctx, "unix", path)
}
