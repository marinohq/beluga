//go:build !linux

package nearby

import (
	"context"
	"io"
)

// Supported reports whether this system has an RFCOMM transport (Linux with BlueZ only).
const Supported = false

// LocalAddress is Linux-only (BlueZ).
func LocalAddress(uint16) ([6]byte, error) { return [6]byte{}, ErrUnsupported }

// RFCOMM is Linux-only (BlueZ); elsewhere every call fails with ErrUnsupported.
type RFCOMM struct {
	Channel uint8
	Dev     uint16
}

func (*RFCOMM) Handles(string) bool { return false }
func (*RFCOMM) Dial(context.Context, string) (io.ReadWriteCloser, error) {
	return nil, ErrUnsupported
}
func (*RFCOMM) Listen(func(io.ReadWriteCloser)) error { return ErrUnsupported }
func (*RFCOMM) Hint() string                          { return "" }
func (*RFCOMM) Close() error                          { return nil }
