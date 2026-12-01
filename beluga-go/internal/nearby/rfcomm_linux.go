//go:build linux

package nearby

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	btprotoHCI    = 1
	btprotoRFCOMM = 3
	hciGetDevInfo = 0x800448D3 // _IOR('H', 211, int)
	devInfoLen    = 92
)

// Supported reports whether this system has an RFCOMM transport (Linux with BlueZ only).
const Supported = true

// LocalAddress reads adapter hciN's address with the HCIGETDEVINFO ioctl (no root needed).
func LocalAddress(dev uint16) ([6]byte, error) {
	var mac [6]byte
	fd, err := unix.Socket(unix.AF_BLUETOOTH, unix.SOCK_RAW|unix.SOCK_CLOEXEC, btprotoHCI)
	if err != nil {
		return mac, fmt.Errorf("%w: %w", ErrUnsupported, err)
	}
	defer func() { _ = unix.Close(fd) }()
	buf := make([]byte, devInfoLen)
	binary.LittleEndian.PutUint16(buf, dev)
	if _, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), hciGetDevInfo, uintptr(unsafe.Pointer(&buf[0]))); errno != 0 { //nolint:gosec // fixed-size buffer for the kernel's struct hci_dev_info
		return mac, fmt.Errorf("nearby: no adapter hci%d: %w", dev, errno)
	}
	for i := range 6 { // bdaddr_t is little-endian
		mac[i] = buf[10+5-i]
	}
	return mac, nil
}

// fileConn turns a connected socket into a pollable *os.File, so reads and writes honour deadlines.
func fileConn(fd int) (*os.File, error) {
	if err := unix.SetNonblock(fd, true); err != nil {
		_ = unix.Close(fd)
		return nil, err
	}
	return os.NewFile(uintptr(fd), "rfcomm"), nil //nolint:gosec // fd is a valid socket descriptor
}

// RFCOMM is the real Bluetooth transport. The adapter is never made discoverable.
type RFCOMM struct {
	Channel uint8 // 1-30
	Dev     uint16

	mu   sync.Mutex
	fd   int
	hint string
	open bool
}

// Handles reports bt: hints.
func (r *RFCOMM) Handles(h string) bool { _, _, err := ParseHint(h); return err == nil }

// Dial connects to a bt:<MAC>/<channel> hint; ctx cancels a slow connect.
func (r *RFCOMM) Dial(ctx context.Context, h string) (io.ReadWriteCloser, error) {
	mac, ch, err := ParseHint(h)
	if err != nil {
		return nil, err
	}
	fd, err := unix.Socket(unix.AF_BLUETOOTH, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, btprotoRFCOMM)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnsupported, err)
	}
	var le [6]uint8
	for i := range 6 {
		le[i] = mac[5-i]
	}
	done := make(chan error, 1)
	go func() { done <- unix.Connect(fd, &unix.SockaddrRFCOMM{Addr: le, Channel: ch}) }()
	select {
	case err = <-done:
	case <-ctx.Done():
		_ = unix.Shutdown(fd, unix.SHUT_RDWR)
		<-done //nolint:errcheck // the shutdown makes connect return; ctx.Err() replaces its error
		err = ctx.Err()
	}
	if err != nil {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("nearby: connect: %w", err)
	}
	return fileConn(fd)
}

// Listen binds the channel on any local adapter and accepts in the background.
func (r *RFCOMM) Listen(accept func(io.ReadWriteCloser)) error {
	mac, err := LocalAddress(r.Dev)
	if err != nil {
		return err
	}
	fd, err := unix.Socket(unix.AF_BLUETOOTH, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, btprotoRFCOMM)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnsupported, err)
	}
	if err := unix.Bind(fd, &unix.SockaddrRFCOMM{Channel: r.Channel}); err != nil {
		_ = unix.Close(fd)
		return fmt.Errorf("nearby: bind channel %d: %w", r.Channel, err)
	}
	if err := unix.SetNonblock(fd, true); err != nil {
		_ = unix.Close(fd)
		return err
	}
	if err := unix.Listen(fd, 4); err != nil {
		_ = unix.Close(fd)
		return fmt.Errorf("nearby: listen: %w", err)
	}
	r.mu.Lock()
	r.fd, r.hint, r.open = fd, FormatHint(mac, r.Channel), true
	r.mu.Unlock()
	go r.acceptLoop(fd, accept)
	return nil
}

// acceptLoop polls instead of blocking in accept(2): closing a socket from another goroutine does not reliably wake a
// blocked accept on Linux, and Close must stop this loop.
func (r *RFCOMM) acceptLoop(fd int, accept func(io.ReadWriteCloser)) {
	defer func() { _ = unix.Close(fd) }() // the loop owns fd, so Close never races a poll on a reused number
	for {
		r.mu.Lock()
		open := r.open
		r.mu.Unlock()
		if !open {
			return
		}
		pfd := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}} //nolint:gosec // fds fit in int32
		n, err := unix.Poll(pfd, 500)
		if err != nil && !errors.Is(err, unix.EINTR) {
			return
		}
		if n == 0 || pfd[0].Revents&unix.POLLIN == 0 {
			continue
		}
		nfd, _, err := unix.Accept4(fd, unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK)
		if err != nil {
			if errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EINTR) {
				continue
			}
			return
		}
		if f, err := fileConn(nfd); err == nil {
			go accept(f)
		}
	}
}

// Hint is bt:<adapter MAC>/<channel> once listening.
func (r *RFCOMM) Hint() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.hint
}

// Close stops listening; shutdown unblocks the accept loop.
func (r *RFCOMM) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.open {
		return nil
	}
	r.open = false
	_ = unix.Shutdown(r.fd, unix.SHUT_RDWR) // wakes the poll; the accept loop closes fd on its way out
	return nil
}
