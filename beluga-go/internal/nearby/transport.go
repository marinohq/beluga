package nearby

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// ErrUnsupported means this system has no Bluetooth sockets.
var ErrUnsupported = errors.New("nearby: Bluetooth RFCOMM is not supported here")

// Transport carries the profile: RFCOMM for real, or TCP to emulate it in tests and the testbed.
type Transport interface {
	// Handles reports whether this transport can dial hint.
	Handles(hint string) bool
	// Dial opens a raw connection for hint.
	Dial(ctx context.Context, hint string) (io.ReadWriteCloser, error)
	// Listen accepts connections and hands each to accept, until Close.
	Listen(accept func(io.ReadWriteCloser)) error
	// Hint is this node's own hint for invites ("" before Listen).
	Hint() string
	Close() error
}

var btHint = regexp.MustCompile(`^bt:((?:[0-9A-F]{2}:){5}[0-9A-F]{2})/([0-9]{1,2})$`)

// ParseHint splits a bt:<MAC>/<channel> hint (spec/py-transport.md).
func ParseHint(h string) (mac [6]byte, channel uint8, err error) {
	m := btHint.FindStringSubmatch(h)
	if m == nil {
		return mac, 0, fmt.Errorf("nearby: bad hint")
	}
	ch, _ := strconv.Atoi(m[2]) //nolint:errcheck // the regexp allows digits only
	if ch < 1 || ch > 30 {
		return mac, 0, fmt.Errorf("nearby: channel outside 1-30")
	}
	for i, part := range strings.Split(m[1], ":") {
		v, _ := strconv.ParseUint(part, 16, 8) //nolint:errcheck // the regexp allows hex only
		mac[i] = byte(v)
	}
	return mac, uint8(ch), nil
}

// FormatHint is the inverse of ParseHint.
func FormatHint(mac [6]byte, channel uint8) string {
	return fmt.Sprintf("bt:%02X:%02X:%02X:%02X:%02X:%02X/%d", mac[0], mac[1], mac[2], mac[3], mac[4], mac[5], channel)
}

// TCP emulates the nearby channel over TCP: the same profile bytes, a different socket. It is for tests and the
// testbed (containers have no radios), and it is exactly the Python prototype's own TCP transport, so a Go node
// using it talks to Python nodes. Its hints are Python-style host:port.
type TCP struct {
	Addr      string // listen address, host:port
	Advertise string // hint to put in invites; default the listen address

	mu sync.Mutex
	ln net.Listener
}

// Handles reports host:port hints (not multiaddrs, Bluetooth or relay hints).
func (t *TCP) Handles(h string) bool {
	if strings.HasPrefix(h, "/") || strings.Contains(h, "bt:") || strings.HasPrefix(h, "relay:") {
		return false
	}
	_, _, err := net.SplitHostPort(h)
	return err == nil
}

// Dial connects over TCP.
func (t *TCP) Dial(ctx context.Context, h string) (io.ReadWriteCloser, error) {
	var d net.Dialer
	return d.DialContext(ctx, "tcp", h)
}

// Listen accepts TCP connections.
func (t *TCP) Listen(accept func(io.ReadWriteCloser)) error {
	var lc net.ListenConfig
	ln, err := lc.Listen(context.Background(), "tcp", t.Addr)
	if err != nil {
		return err
	}
	t.mu.Lock()
	t.ln = ln
	t.mu.Unlock()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go accept(c)
		}
	}()
	return nil
}

// Hint returns the advertised host:port.
func (t *TCP) Hint() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.Advertise != "" {
		return t.Advertise
	}
	if t.ln == nil {
		return ""
	}
	return t.ln.Addr().String()
}

// Close stops listening.
func (t *TCP) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.ln == nil {
		return nil
	}
	return t.ln.Close()
}
