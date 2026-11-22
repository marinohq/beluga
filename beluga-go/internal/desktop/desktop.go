// Package desktop is the logic of the Beluga desktop app (beluga-go/desktop, Wails): the few actions its screens
// need, each checking its arguments, and the node's events turned into UI events. It does not import Wails, so it is
// tested here with a fake node; the Wails module only binds these methods. Plan: localspace/plans/gui-research-and-plan.md.
//
// Security (plan §4): the frontend gets no generic "call any API method"; every string a contact controls is cleaned
// (client.Clean) before it reaches the webview, which renders it as text only.
package desktop

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/marino/beluga/beluga-go/internal/client"
)

// MaxText is the longest message the composer accepts, in bytes; the node rejects what doesn't fit an envelope.
const MaxText = 16 * 1024

// EventName is the Wails event the frontend listens to; Stopped is emitted once when the node goes away.
const (
	EventName = "beluga:event"
	Stopped   = "node.stopped"
)

var shortRe = regexp.MustCompile(`^[0-9a-f]{16}$`)

// Info is this node, for the window title and the "you" label.
type Info struct {
	Name  string `json:"name"`
	Short string `json:"short"`
}

// Event is a node event the UI uses (G1: contacts, presence, chat). Fields unused by a type are empty.
type Event struct {
	Type    string          `json:"type"`
	Contact *client.Contact `json:"contact,omitempty"` // contact.added, contact.removed
	Short   string          `json:"short,omitempty"`   // contact.presence
	Online  bool            `json:"online,omitempty"`
	Message *client.Message `json:"message,omitempty"` // chat.message, chat.sent, chat.state
	Name    string          `json:"name,omitempty"`    // sender of chat.message
	Error   string          `json:"error,omitempty"`   // node.stopped
}

// Service holds the node connection. Emit sends one event to the frontend (Wails app.Event.Emit in the app).
type Service struct {
	API  client.API
	Emit func(name string, data any)
}

func (s *Service) Info() (Info, error) {
	var r Info
	if err := s.API.Call("node.info", nil, &r); err != nil {
		return Info{}, err
	}
	r.Name = client.Clean(r.Name, false)
	return r, nil
}

func (s *Service) Contacts() ([]client.Contact, error) {
	var r struct {
		Contacts []client.Contact `json:"contacts"`
	}
	if err := s.API.Call("contact.list", nil, &r); err != nil {
		return nil, err
	}
	for i := range r.Contacts {
		cleanContact(&r.Contacts[i])
	}
	if r.Contacts == nil {
		r.Contacts = []client.Contact{}
	}
	return r.Contacts, nil
}

func (s *Service) History(short string) ([]client.Message, error) {
	if !shortRe.MatchString(short) {
		return nil, errors.New("not a contact ID")
	}
	var r struct {
		Messages []client.Message `json:"messages"`
	}
	if err := s.API.Call("chat.history", map[string]any{"contact": short}, &r); err != nil {
		return nil, err
	}
	for i := range r.Messages {
		r.Messages[i].Text = client.Clean(r.Messages[i].Text, true)
	}
	if r.Messages == nil {
		r.Messages = []client.Message{}
	}
	return r.Messages, nil
}

// Send sends a message. A contact who is offline is not an error: the message stays pending (spec/local-api.md).
func (s *Service) Send(short, text string) (client.Message, error) {
	if !shortRe.MatchString(short) {
		return client.Message{}, errors.New("not a contact ID")
	}
	text = strings.TrimSpace(text)
	switch {
	case text == "":
		return client.Message{}, errors.New("the message is empty")
	case !utf8.ValidString(text):
		return client.Message{}, errors.New("the message is not valid text")
	case len(text) > MaxText:
		return client.Message{}, errors.New("the message is too long")
	}
	var m client.Message
	if err := s.API.Call("chat.send", map[string]any{"contact": short, "text": text}, &m); err != nil {
		return client.Message{}, err
	}
	m.Text = client.Clean(m.Text, true)
	return m, nil
}

// Forward relays node events to the frontend until the stream ends, then emits node.stopped. Run it in its own
// goroutine; closing the connection ends it.
func (s *Service) Forward(ev client.Events) {
	for {
		raw, err := ev.Next()
		if err != nil {
			s.Emit(EventName, Event{Type: Stopped, Error: "the node stopped"})
			return
		}
		if e, ok := convert(raw); ok {
			s.Emit(EventName, e)
		}
	}
}

// convert keeps the event types the UI knows and cleans what a contact controls.
func convert(raw map[string]any) (Event, bool) {
	t, _ := raw["type"].(string)
	e := Event{Type: t}
	switch t {
	case "contact.added", "contact.removed":
		var c client.Contact
		if !decode(raw["contact"], &c) {
			return e, false
		}
		cleanContact(&c)
		e.Contact = &c
	case "contact.presence":
		e.Short, _ = raw["contact"].(string)
		e.Online, _ = raw["online"].(bool)
		if !shortRe.MatchString(e.Short) {
			return e, false
		}
	case "chat.message", "chat.sent", "chat.state":
		var m client.Message
		if !decode(raw["message"], &m) {
			return e, false
		}
		m.Text = client.Clean(m.Text, true)
		e.Message = &m
		name, _ := raw["name"].(string)
		e.Name = client.Clean(name, false)
	default:
		return e, false
	}
	return e, true
}

func cleanContact(c *client.Contact) { c.Name = client.Clean(c.Name, false) }

// decode turns an event's JSON object (already a map) into a typed value.
func decode(v any, out any) bool {
	if _, ok := v.(map[string]any); !ok {
		return false
	}
	b, err := json.Marshal(v)
	return err == nil && json.Unmarshal(b, out) == nil
}
