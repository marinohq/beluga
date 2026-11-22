//go:build unix

package lan

import (
	"net"

	"golang.org/x/sys/unix"
)

func setMulticastTTL1(c *net.UDPConn) {
	raw, err := c.SyscallConn()
	if err != nil {
		return
	}
	_ = raw.Control(func(fd uintptr) {
		_ = unix.SetsockoptInt(int(fd), unix.IPPROTO_IP, unix.IP_MULTICAST_TTL, 1) //nolint:gosec // fd fits an int
	})
}
