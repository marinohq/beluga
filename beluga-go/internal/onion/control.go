// Package onion runs Tor for the last route to a contact (ADR 0018): an onion service that reaches this node from
// anywhere, with nothing set up by the user, and a SOCKS dialer to contacts' onion services. Tor is the Tor Project's
// own program, shipped with the app; this package speaks its control protocol (control-spec.txt) and SOCKS5 itself.
package onion

import (
	"bufio"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"time"
)

// ErrControl is a control-port reply that wasn't "250 OK", or a connection that broke.
var ErrControl = errors.New("onion: tor control")

// maxLine bounds one reply line from tor (a line is short; an onion key blob is about 100 bytes).
const maxLine = 64 << 10

// Control is a connection to tor's control port: one command at a time.
type Control struct {
	conn net.Conn
	r    *bufio.Reader
}

// DialControl connects to the control port at addr and authenticates with the cookie file tor wrote.
func DialControl(ctx context.Context, addr, cookieFile string) (*Control, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrControl, err)
	}
	c := &Control{conn: conn, r: bufio.NewReaderSize(conn, 4096)}
	cookie, err := os.ReadFile(cookieFile) //nolint:gosec // tor's cookie in this node's own data directory
	if err != nil || len(cookie) != 32 {
		_ = conn.Close()
		return nil, fmt.Errorf("%w: cookie: %v", ErrControl, err) //nolint:errorlint // only the text matters here
	}
	if _, err := c.Do(ctx, "AUTHENTICATE "+hex.EncodeToString(cookie)); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return c, nil
}

// Close ends the control connection. Tor started with __OwningControllerProcess keeps running until this process
// ends; Stop ends it at once.
func (c *Control) Close() error { return c.conn.Close() }

// Do sends one command and returns the reply's lines, without status codes; any reply but 250 is an error.
func (c *Control) Do(ctx context.Context, cmd string) ([]string, error) {
	if strings.ContainsAny(cmd, "\r\n") {
		return nil, fmt.Errorf("%w: a command is one line", ErrControl)
	}
	deadline := time.Now().Add(30 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = c.conn.SetDeadline(deadline)
	defer func() { _ = c.conn.SetDeadline(time.Time{}) }()
	if _, err := c.conn.Write([]byte(cmd + "\r\n")); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrControl, err)
	}
	var lines []string
	for {
		line, err := c.readLine()
		if err != nil {
			return nil, err
		}
		if len(line) < 4 {
			return nil, fmt.Errorf("%w: short reply", ErrControl)
		}
		code, sep, text := line[:3], line[3], line[4:]
		if code != "250" {
			return nil, fmt.Errorf("%w: %s %s", ErrControl, code, text)
		}
		switch sep {
		case ' ':
			return append(lines, text), nil
		case '-':
			lines = append(lines, text)
		case '+': // a data reply: lines up to "."
			lines = append(lines, text)
			for {
				d, err := c.readLine()
				if err != nil {
					return nil, err
				}
				if d == "." {
					break
				}
				lines = append(lines, d)
			}
		default:
			return nil, fmt.Errorf("%w: bad reply", ErrControl)
		}
		if len(lines) > 1024 {
			return nil, fmt.Errorf("%w: reply too long", ErrControl)
		}
	}
}

func (c *Control) readLine() (string, error) {
	line, err := c.r.ReadSlice('\n')
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrControl, err)
	}
	if len(line) > maxLine {
		return "", fmt.Errorf("%w: line too long", ErrControl)
	}
	return strings.TrimRight(string(line), "\r\n"), nil
}

// GetInfo returns one GETINFO value.
func (c *Control) GetInfo(ctx context.Context, key string) (string, error) {
	lines, err := c.Do(ctx, "GETINFO "+key)
	if err != nil {
		return "", err
	}
	for _, l := range lines {
		if v, ok := strings.CutPrefix(l, key+"="); ok {
			return strings.Trim(v, `"`), nil
		}
	}
	return "", fmt.Errorf("%w: no %s", ErrControl, key)
}

// Service is an onion service tor publishes for this node.
type Service struct {
	ID  string // the 56-character v3 address, without ".onion"
	Key string // "ED25519-V3:<base64>", to publish the same address after a restart
}

// AddOnion publishes an onion service whose virtual port forwards to target ("127.0.0.1:<port>"). key is a Key from
// an earlier call, or "" for a new address. The service ends with the control connection's tor process.
func (c *Control) AddOnion(ctx context.Context, key string, port int, target string) (Service, error) {
	spec := "NEW:ED25519-V3"
	if key != "" {
		if !strings.HasPrefix(key, "ED25519-V3:") || strings.ContainsAny(key, " \r\n") {
			return Service{}, fmt.Errorf("%w: bad key", ErrControl)
		}
		spec = key
	}
	lines, err := c.Do(ctx, fmt.Sprintf("ADD_ONION %s Port=%d,%s", spec, port, target))
	if err != nil {
		return Service{}, err
	}
	s := Service{Key: key}
	for _, l := range lines {
		if v, ok := strings.CutPrefix(l, "ServiceID="); ok {
			s.ID = v
		}
		if v, ok := strings.CutPrefix(l, "PrivateKey="); ok {
			s.Key = v
		}
	}
	if !ValidID(s.ID) || s.Key == "" {
		return Service{}, fmt.Errorf("%w: no service in the reply", ErrControl)
	}
	return s, nil
}

// DelOnion takes down the onion service id that this control connection published (AddOnion).
func (c *Control) DelOnion(ctx context.Context, id string) error {
	if !ValidID(id) {
		return fmt.Errorf("%w: bad service ID", ErrControl)
	}
	_, err := c.Do(ctx, "DEL_ONION "+id)
	return err
}

// Renetwork makes tor drop every connection and build new ones: after the device moved to another network, the old
// ones can look alive for minutes while they carry nothing, an onion service's introduction circuits included.
func (c *Control) Renetwork(ctx context.Context) error {
	if _, err := c.Do(ctx, "SETCONF DisableNetwork=1"); err != nil {
		return err
	}
	_, err := c.Do(ctx, "SETCONF DisableNetwork=0")
	return err
}

// ValidID reports whether id has the shape of a v3 onion address (56 base32 characters, lowercase).
func ValidID(id string) bool {
	if len(id) != 56 {
		return false
	}
	for _, r := range id {
		if (r < 'a' || r > 'z') && (r < '2' || r > '7') {
			return false
		}
	}
	return true
}
