package api

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"time"
)

// maxAnswer is the longest line a client takes. Servers keep under MaxLine; older ones didn't.
const maxAnswer = 16 << 20

// ErrTooLarge is an answer above maxAnswer. The line was skipped, so the connection stays usable.
var ErrTooLarge = errors.New("api: the answer is too large")

// Client talks to a node's local API. After an error that is neither *Error nor ErrTooLarge the connection is out of
// step with the node: close it and Dial again (client.Conn does).
type Client struct {
	conn net.Conn
	r    *bufio.Reader
	next int
}

// Dial connects to the socket at path.
func Dial(path string) (*Client, error) {
	conn, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(context.Background(), "unix", path)
	if err != nil {
		return nil, fmt.Errorf("api: dial: %w", err)
	}
	return &Client{conn: conn, r: bufio.NewReaderSize(conn, 64*1024)}, nil
}

// Close closes the connection.
func (c *Client) Close() error { return c.conn.Close() }

func (c *Client) readLine() ([]byte, error) {
	var line []byte
	tooLarge := false
	for {
		part, err := c.r.ReadSlice('\n')
		if tooLarge = tooLarge || len(line)+len(part) > maxAnswer; tooLarge {
			line = nil // keep reading to the end of the line
		} else {
			line = append(line, part...)
		}
		switch {
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		case errors.Is(err, io.EOF):
			return nil, errors.New("api: node closed the connection")
		case err != nil:
			return nil, fmt.Errorf("api: read: %w", err)
		case tooLarge:
			return nil, ErrTooLarge
		}
		return line, nil
	}
}

// Call sends one request and decodes the result into out (which may be nil).
func (c *Client) Call(method string, params, out any) error {
	c.next++
	if params == nil {
		params = map[string]any{}
	}
	req := map[string]any{"jsonrpc": "2.0", "id": c.next, "method": method, "params": params}
	if err := json.NewEncoder(c.conn).Encode(req); err != nil {
		return fmt.Errorf("api: write: %w", err)
	}
	line, err := c.readLine()
	if err != nil {
		return err
	}
	var resp struct {
		ID     int             `json:"id"`
		Result json.RawMessage `json:"result"`
		Error  *Error          `json:"error"`
	}
	if err := json.Unmarshal(line, &resp); err != nil {
		return fmt.Errorf("api: bad response: %w", err)
	}
	if resp.ID != c.next {
		return errors.New("api: answer to another request")
	}
	if resp.Error != nil {
		return resp.Error
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(resp.Result, out)
}

// Subscribe switches the connection to event streaming. Events after Subscribe returns are
// delivered by Next.
func (c *Client) Subscribe() error { return c.Call("events.subscribe", nil, nil) }

// Next blocks for the next event.
func (c *Client) Next() (map[string]any, error) {
	line, err := c.readLine()
	if err != nil {
		return nil, err
	}
	var note struct {
		Method string         `json:"method"`
		Params map[string]any `json:"params"`
	}
	if err := json.Unmarshal(line, &note); err != nil {
		return nil, fmt.Errorf("api: bad event: %w", err)
	}
	return note.Params, nil
}
