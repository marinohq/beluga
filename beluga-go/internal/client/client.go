// Package client is the shared side of a local-API client (spec/local-api.md): the connections, the JSON types and
// starting a node. The terminal app (internal/tui) and the desktop app use it, so both drive the Go node and the
// Python node alike and never hold protocol state themselves.
package client

import (
	"fmt"
	"sync"

	"github.com/marinohq/beluga/beluga-go/internal/api"
)

// API is what an app needs from a node: JSON-RPC calls. Tests use a fake.
type API interface {
	Call(method string, params, out any) error
}

// Events delivers the node's event stream, one event per Next call.
type Events interface {
	Next() (map[string]any, error)
}

// Contact and Message mirror the local API's JSON.
type Contact struct {
	NodeID   string `json:"node_id"`
	Short    string `json:"short"`
	Name     string `json:"name"`
	Verified bool   `json:"verified"`
	Online   bool   `json:"online"`
}

type Message struct {
	ID       string `json:"id"`
	Contact  string `json:"contact"`
	Outgoing bool   `json:"outgoing"`
	Text     string `json:"text"`
	SentAtMS int64  `json:"sent_at_ms"`
	State    string `json:"state"`
	File     *File  `json:"file,omitempty"` // a file item (spec/local-api.md); Text is ""
}

// File is the attachment of a file item. Path is where the file is on this machine; apps that hand messages to a
// less trusted layer (the desktop webview) keep it to themselves.
type File struct {
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	Mime     string `json:"mime"`
	Path     string `json:"path,omitempty"`
	Transfer string `json:"transfer,omitempty"`
	// Image is set by the desktop app (never by the node): the file can be shown inline (Service.Media).
	Image bool `json:"image,omitempty"`
}

// Conn serialises calls on one connection: apps call from many goroutines, and one API connection carries one
// request at a time.
type Conn struct {
	mu     sync.Mutex
	c      *api.Client // guarded by mu
	socket string
}

// Call runs one request on the shared connection.
func (l *Conn) Call(method string, params, out any) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.c.Call(method, params, out)
}

// CallLong runs a call on a fresh connection, for calls that can take minutes (file.send, contact.add), so the
// shared one stays free for chat.
func (l *Conn) CallLong(method string, params, out any) error {
	c, err := api.Dial(l.socket)
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	return c.Call(method, params, out)
}

// LongCall uses CallLong when a supports it; fakes in tests fall back to Call.
func LongCall(a API, method string, params, out any) error {
	if lc, ok := a.(interface {
		CallLong(method string, params, out any) error
	}); ok {
		return lc.CallLong(method, params, out)
	}
	return a.Call(method, params, out)
}

// Connect opens two connections to the node's socket: one for calls, one subscribed to events. closeAll closes both,
// which also ends a blocked Events.Next.
func Connect(socket string) (calls *Conn, events Events, closeAll func(), err error) {
	c, err := api.Dial(socket)
	if err != nil {
		return nil, nil, nil, err
	}
	ev, err := api.Dial(socket)
	if err != nil {
		_ = c.Close()
		return nil, nil, nil, err
	}
	if err := ev.Subscribe(); err != nil {
		_ = c.Close()
		_ = ev.Close()
		return nil, nil, nil, err
	}
	closeAll = func() { _ = c.Close(); _ = ev.Close() }
	return &Conn{c: c, socket: socket}, ev, closeAll, nil
}

// Body is how a terminal shows a message: its text, or for a file item "[file: name, size]". The caller cleans it
// for display like any text from a contact.
func (m Message) Body() string {
	if m.File == nil {
		return m.Text
	}
	return fmt.Sprintf("[file: %s, %s]", m.File.Name, HumanSize(m.File.Size))
}

// StateNote is the few words a terminal shows after an outgoing message that isn't simply delivered.
func (m Message) StateNote() string {
	if !m.Outgoing {
		return ""
	}
	switch m.State {
	case "pending", "waiting":
		return " (waiting)"
	case "sending":
		return " (sending)"
	case "failed":
		return " (not sent)"
	}
	return ""
}

// HumanSize formats a byte count in binary units ("1.5 MiB").
func HumanSize(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	v, units := float64(n)/1024, []string{"KiB", "MiB", "GiB", "TiB"}
	i := 0
	for v >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	if v < 10 {
		return fmt.Sprintf("%.1f %s", v, units[i])
	}
	return fmt.Sprintf("%.0f %s", v, units[i])
}
