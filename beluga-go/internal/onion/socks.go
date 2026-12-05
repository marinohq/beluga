package onion

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"time"
)

// ErrSocks is a SOCKS5 connection through tor that failed: tor couldn't reach the onion service, or answered wrong.
var ErrSocks = errors.New("onion: socks")

// SocksError is tor's refusal of a SOCKS5 connection, with its reply code. Tor started with ExtendedErrors (Start
// does) says why an onion service couldn't be reached (codes 0xF0-0xF7, tor's socks-extensions.txt); without it,
// nearly every failure is code 4. errors.Is(err, ErrSocks) holds for it.
type SocksError struct{ Code byte }

func (e *SocksError) Error() string {
	return fmt.Sprintf("onion: socks: reply %#x (%s)", e.Code, e.Reason())
}

// Is makes a SocksError an ErrSocks.
func (e *SocksError) Is(target error) bool { return target == ErrSocks }

// Reason says in a few words why tor couldn't connect. It names no address, so it is safe to log and to show.
func (e *SocksError) Reason() string {
	switch e.Code {
	case 0xF0:
		return "its onion address isn't published: their Beluga isn't running Tor"
	case 0xF1:
		return "its onion address has a broken record"
	case 0xF2:
		return "its onion address is published but nobody answers there"
	case 0xF3:
		return "tor couldn't finish the connection"
	case 0xF4, 0xF5:
		return "the onion service wants a key Beluga doesn't use"
	case 0xF6:
		return "the onion address in the invite is broken"
	case 0xF7:
		return "it didn't answer in time"
	case 1:
		return "tor failed"
	case 4:
		return "tor found no way to it"
	case 5:
		return "it refused the connection"
	case 6:
		return "tor gave up waiting"
	default:
		return "tor refused"
	}
}

// DialSocks connects to host:port (an onion address) through tor's SOCKS5 port at proxy (RFC 1928, no
// authentication, the name resolved by tor). The returned connection carries the stream to the onion service.
func DialSocks(ctx context.Context, proxy, host string, port int) (net.Conn, error) {
	if len(host) == 0 || len(host) > 255 || port <= 0 || port > 65535 {
		return nil, fmt.Errorf("%w: bad address", ErrSocks)
	}
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", proxy)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrSocks, err)
	}
	// A first connection to a contact's onion service takes about 5 s (measured); tor itself gives up after 120.
	deadline := time.Now().Add(2 * time.Minute)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	_ = conn.SetDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	defer stop()
	if err := handshake(conn, host, port); err != nil {
		_ = conn.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	return conn, nil
}

func handshake(conn net.Conn, host string, port int) error {
	if _, err := conn.Write([]byte{5, 1, 0}); err != nil {
		return fmt.Errorf("%w: %w", ErrSocks, err)
	}
	var b [2]byte
	if _, err := io.ReadFull(conn, b[:]); err != nil || b != [2]byte{5, 0} {
		return fmt.Errorf("%w: no-auth refused", ErrSocks)
	}
	req := append([]byte{5, 1, 0, 3, byte(len(host))}, host...) //nolint:gosec // checked to be at most 255
	req = binary.BigEndian.AppendUint16(req, uint16(port))      //nolint:gosec // checked to be in 1..65535
	if _, err := conn.Write(req); err != nil {
		return fmt.Errorf("%w: %w", ErrSocks, err)
	}
	var head [4]byte
	if _, err := io.ReadFull(conn, head[:]); err != nil {
		return fmt.Errorf("%w: %w", ErrSocks, err)
	}
	if head[0] != 5 || head[1] != 0 {
		if head[0] != 5 {
			return fmt.Errorf("%w: not SOCKS5", ErrSocks)
		}
		return &SocksError{Code: head[1]}
	}
	var skip int
	switch head[3] {
	case 1:
		skip = 4 + 2
	case 4:
		skip = 16 + 2
	case 3:
		var n [1]byte
		if _, err := io.ReadFull(conn, n[:]); err != nil {
			return fmt.Errorf("%w: %w", ErrSocks, err)
		}
		skip = int(n[0]) + 2
	default:
		return fmt.Errorf("%w: bad address type", ErrSocks)
	}
	if _, err := io.CopyN(io.Discard, conn, int64(skip)); err != nil {
		return fmt.Errorf("%w: %w", ErrSocks, err)
	}
	return nil
}
