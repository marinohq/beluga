// Package client is the shared side of a local-API client (spec/local-api.md): the connections, the JSON types and
// starting a node. The terminal app (internal/tui) and the desktop app use it, so both drive the Go node and the
// Python node alike and never hold protocol state themselves.
package client

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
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
	Route    string `json:"route"`    // while online: "direct", "relay" or "tor"; "" when the node doesn't say
	Unread   int    `json:"unread"`   // messages the user hasn't seen, shared by the node's apps
	Portrait string `json:"portrait"` // a drawn Balu the contact chose ("wave-3"), or ""
	Picture  string `json:"picture"`  // hex hash of the contact's own picture (picture.get), or ""
}

// Pending is an invite the node keeps trying because its inviter didn't answer yet (contact.pending, Go node only).
type Pending struct {
	Short     string `json:"short"`
	Name      string `json:"name"`
	SinceMS   int64  `json:"since_ms"`
	ExpiresMS int64  `json:"expires_ms"`
}

type Message struct {
	ID       string `json:"id"`
	Contact  string `json:"contact"`
	Outgoing bool   `json:"outgoing"`
	Text     string `json:"text"`
	SentAtMS int64  `json:"sent_at_ms"`
	State    string `json:"state"`
	File     *File  `json:"file,omitempty"` // a file item (spec/local-api.md); Text is ""
	// The conversation log (spec/local-api.md, chat 0.3); empty for messages from 0.2 nodes.
	ReplyTo   string     `json:"reply_to,omitempty"`
	Sticker   *Sticker   `json:"sticker,omitempty"` // Text is ""
	Edited    bool       `json:"edited,omitempty"`
	Deleted   bool       `json:"deleted,omitempty"`
	Reactions *Reactions `json:"reactions,omitempty"`
	Lamport   int64      `json:"lamport,omitempty"`
}

// Sticker names a picture of a sticker pack.
type Sticker struct {
	Pack  int `json:"pack"`
	Index int `json:"index"`
}

// Reactions are the one emoji each side put on a message.
type Reactions struct {
	Mine   string `json:"mine,omitempty"`
	Theirs string `json:"theirs,omitempty"`
}

// MaxSentAtMS is the last time a message is shown with, the end of the year 9999.
const MaxSentAtMS int64 = 253402300799999

// UnmarshalJSON bounds the time, which is another person's clock: one that doesn't fit must not take the conversation along.
func (m *Message) UnmarshalJSON(b []byte) error {
	type plain Message
	v := struct {
		*plain
		SentAtMS json.Number `json:"sent_at_ms"`
	}{plain: (*plain)(m)}
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	f, _ := v.SentAtMS.Float64() //nolint:errcheck // out of range is ±Inf, and no number is 0
	m.SentAtMS = BoundMS(f)
	return nil
}

// BoundMS is a message's time as an app can show it.
func BoundMS(ms float64) int64 {
	return int64(max(0, min(ms, float64(MaxSentAtMS))))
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
	// Video is set by the desktop app (never by the node): the file can be played inline (Service.Media).
	Video bool `json:"video,omitempty"`
}

// Conn serialises calls on one connection: apps call from many goroutines, and one API connection carries one
// request at a time. A connection that broke (the node restarted, an answer was cut) is opened again for the next
// call; the call that failed is not repeated, since it may have reached the node.
type Conn struct {
	mu     sync.Mutex // one call at a time
	socket string

	st     sync.Mutex  // never held during a call, so closing ends a call that waits
	c      *api.Client // guarded by st; nil after it broke
	closed bool        // guarded by st
}

// Call runs one request on the shared connection.
func (l *Conn) Call(method string, params, out any) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	c, err := l.conn()
	if err != nil {
		return err
	}
	err = c.Call(method, params, out)
	if _, answered := errors.AsType[*api.Error](err); err != nil && !answered && !errors.Is(err, api.ErrTooLarge) {
		_ = c.Close()
		l.st.Lock()
		l.c = nil
		l.st.Unlock()
	}
	return err
}

func (l *Conn) conn() (*api.Client, error) {
	l.st.Lock()
	defer l.st.Unlock()
	if l.closed {
		return nil, net.ErrClosed
	}
	if l.c == nil {
		c, err := api.Dial(l.socket)
		if err != nil {
			return nil, err
		}
		l.c = c
	}
	return l.c, nil
}

func (l *Conn) close() {
	l.st.Lock()
	defer l.st.Unlock()
	l.closed = true
	if l.c != nil {
		_ = l.c.Close()
		l.c = nil
	}
}

// HistoryLimit is how many messages History loads.
const HistoryLimit = 1000

// History loads the last HistoryLimit messages with a contact, oldest first, page by page (chat.history answers are
// bounded in size).
func History(a API, contact string) ([]Message, error) {
	return Pages(a, contact, func(m Message) string { return m.ID })
}

// Pages is History for any JSON shape of a message; id returns a message's id.
func Pages[M any](a API, contact string, id func(M) string) ([]M, error) {
	out := []M{}
	for {
		p := map[string]any{"contact": contact, "limit": HistoryLimit - len(out)}
		if len(out) > 0 {
			p["before"] = id(out[0])
		}
		var r struct {
			Messages []M  `json:"messages"`
			More     bool `json:"more"`
		}
		if err := a.Call("chat.history", p, &r); err != nil {
			return nil, err
		}
		out = append(r.Messages, out...)
		if !r.More || len(r.Messages) == 0 || len(out) >= HistoryLimit {
			return out[max(0, len(out)-HistoryLimit):], nil
		}
	}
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
	calls = &Conn{c: c, socket: socket}
	closeAll = func() { _ = ev.Close(); calls.close() }
	return calls, ev, closeAll, nil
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
