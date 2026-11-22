package api

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"time"
)

// Client talks to a node's local API.
type Client struct {
	conn net.Conn
	sc   *bufio.Scanner
	next int
}

// Dial connects to the socket at path.
func Dial(path string) (*Client, error) {
	conn, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(context.Background(), "unix", path)
	if err != nil {
		return nil, fmt.Errorf("api: dial: %w", err)
	}
	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 64*1024), MaxLine)
	return &Client{conn: conn, sc: sc}, nil
}

// Close closes the connection.
func (c *Client) Close() error { return c.conn.Close() }

func (c *Client) readLine() ([]byte, error) {
	if !c.sc.Scan() {
		if err := c.sc.Err(); err != nil {
			return nil, fmt.Errorf("api: read: %w", err)
		}
		return nil, errors.New("api: node closed the connection")
	}
	return c.sc.Bytes(), nil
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
		Result json.RawMessage `json:"result"`
		Error  *Error          `json:"error"`
	}
	if err := json.Unmarshal(line, &resp); err != nil {
		return fmt.Errorf("api: bad response: %w", err)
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
