// Package desktop is the logic of the Beluga desktop app (beluga-go/desktop, Wails): the few actions its screens
// need, each checking its arguments, and the node's events turned into UI events. It does not import Wails, so it is
// tested here with a fake node; the Wails module only binds these methods.
//
// Security: the frontend gets no generic "call any API method"; every string a contact controls is cleaned
// (client.Clean) before it reaches the webview, which renders it as text only.
package desktop

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/marinohq/beluga/beluga-go/internal/client"
)

// MaxText is the longest message the composer accepts, in bytes; the node rejects what doesn't fit an envelope.
const MaxText = 16 * 1024

// MaxEmoji is the most bytes of one reaction (wire.MaxEmoji).
const MaxEmoji = 32

// EventName is the Wails event the frontend listens to; Stopped is emitted once when the node goes away. NoteOpened
// (with Short) asks the page to open that contact's conversation: the user clicked its notification.
const (
	EventName  = "beluga:event"
	Stopped    = "node.stopped"
	NoteOpened = "notification.open"
)

// goNode is node.info "impl" of the Go node.
const goNode = "beluga-go"

var shortRe = regexp.MustCompile(`^[0-9a-f]{16}$`)

// Info is this node, for the window title and the "you" label.
type Info struct {
	Name  string `json:"name"`
	Short string `json:"short"`
	Impl  string `json:"impl"`
	// What encrypts the node's data (local-api.md "Protection"): "keyring", "passphrase", "none", or KeyMissing.
	Protection       string `json:"protection"`
	KeyringAvailable bool   `json:"keyring_available"`
	BackupMade       bool   `json:"backup_made"`
	Portrait         string `json:"portrait"`
	Picture          string `json:"picture"`
}

// Event is a node event the UI uses (contacts, presence, chat, files). Fields unused by a type are empty.
type Event struct {
	Type    string           `json:"type"`
	Contact *client.Contact  `json:"contact,omitempty"` // contact.added, contact.removed, contact.updated
	Short   string           `json:"short,omitempty"`   // contact.presence, notification.open; the contact of file.* events
	Online  bool             `json:"online,omitempty"`
	Message *client.Message  `json:"message,omitempty"` // chat.message, chat.sent, chat.state
	ID      string           `json:"id,omitempty"`      // chat.deleted
	Unread  int              `json:"unread"`            // chat.message, chat.read, chat.deleted: the contact's count now
	Name    string           `json:"name,omitempty"`    // sender of chat.message; file name of file.* events
	Error   string           `json:"error,omitempty"`   // node.stopped, file.error
	Lamport int64            `json:"lamport,omitempty"` // chat.read_by: messages up to this one were read
	Kind    string           `json:"kind,omitempty"`    // chat.too_old: what couldn't go (react, edit, delete, read)
	Pending []client.Pending `json:"pending,omitempty"` // contact.pending: the invites the node keeps trying now

	Transfer  string `json:"transfer,omitempty"`  // file.*
	Direction string `json:"direction,omitempty"` // "in" or "out"
	From      string `json:"from,omitempty"`      // file.offer: the contact's name
	Size      int64  `json:"size,omitempty"`
	Done      int64  `json:"done,omitempty"` // file.progress
	Total     int64  `json:"total,omitempty"`
	Saved     bool   `json:"saved,omitempty"` // file.done (in): the node saved it; ShowDownload can open its folder
}

// Service holds the node connection. Emit sends one event to the frontend (Wails app.Event.Emit in the app).
// The optional hooks come from the desktop: Notify shows a system notification, Focused says whether the window
// has focus (notifications only when it doesn't), OpenFolder shows a file in the file manager.
type Service struct {
	API        client.API
	Emit       func(name string, data any)
	Notify     func(id, title, body string) // the same id again replaces it
	Focused    func() bool
	OpenFolder func(path string) error
	// SettingsPath is desktop.toml; "" keeps settings in memory only (tests, the e2e run).
	SettingsPath string
	// SentDir holds the cleaned copies of photos and videos sent (SendFiles); "" sends them as they are.
	SentDir string

	wg        sync.WaitGroup // file.send calls in flight
	downloads downloads
	files     files
	notes     notes
}

func (s *Service) Info() (Info, error) {
	var r Info
	if err := s.API.Call("node.info", nil, &r); err != nil {
		if errors.Is(err, client.ErrKey) {
			return Info{Protection: KeyMissing}, nil
		}
		return Info{}, err
	}
	r.Name = client.Clean(r.Name, false)
	cleanFace(&r.Portrait, &r.Picture)
	// The app's words say that messages are locked and a recovery file brings them back. That is the Go node: the Python
	// one encrypts only its identity file and exports no backup, so the app claims and offers nothing.
	if r.Impl != goNode {
		r.Protection, r.KeyringAvailable, r.BackupMade = "", false, false
	}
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
	ms, err := client.History(s.API, short)
	if err != nil {
		return nil, err
	}
	for i := range ms {
		s.track(&ms[i])
	}
	return ms, nil
}

// Send sends a message. A contact who is offline is not an error: the message stays pending (spec/local-api.md).
func (s *Service) Send(short, text string) (client.Message, error) { return s.Reply(short, text, "") }

// Reply sends a text that answers the message replyTo ("" for none).
func (s *Service) Reply(short, text, replyTo string) (client.Message, error) {
	if !shortRe.MatchString(short) {
		return client.Message{}, errors.New("not a contact ID")
	}
	if replyTo != "" && !idRe.MatchString(replyTo) {
		return client.Message{}, errors.New("not a message")
	}
	text, err := checkText(text)
	if err != nil {
		return client.Message{}, err
	}
	params := map[string]any{"contact": short, "text": text}
	if replyTo != "" {
		params["reply_to"] = replyTo
	}
	var m client.Message
	if err := s.API.Call("chat.send", params, &m); err != nil {
		return client.Message{}, err
	}
	s.track(&m)
	return m, nil
}

func checkText(text string) (string, error) {
	text = strings.TrimSpace(text)
	switch {
	case text == "":
		return "", errors.New("the message is empty")
	case !utf8.ValidString(text):
		return "", errors.New("the message is not valid text")
	case len(text) > MaxText:
		return "", errors.New("the message is too long")
	}
	return text, nil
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
		e, ok := convert(raw)
		if !ok {
			continue
		}
		if e.Message != nil {
			s.track(e.Message)
		}
		if e.Type == "contact.removed" && e.Contact != nil {
			s.files.drop(e.Contact.Short)
			s.notes.read(e.Contact.Short)
		}
		if e.Type == "file.done" && e.Direction == "in" {
			if p, _ := raw["path"].(string); p != "" {
				s.downloads.put(e.Transfer, p)
				e.Saved = true
			}
		}
		s.Emit(EventName, e)
		s.notify(e)
	}
}

// convert keeps the event types the UI knows and cleans what a contact controls.
func convert(raw map[string]any) (Event, bool) {
	t, _ := raw["type"].(string)
	e := Event{Type: t}
	switch t {
	case "contact.added", "contact.removed", "contact.updated":
		var c client.Contact
		if !decode(raw["contact"], &c) {
			return e, false
		}
		if !shortRe.MatchString(c.Short) {
			return e, false
		}
		cleanContact(&c)
		e.Contact = &c
	case "contact.pending":
		list, ok := raw["pending"].([]any)
		if !ok {
			return e, false
		}
		var ps []client.Pending
		for _, v := range list {
			var p client.Pending
			if decode(v, &p) {
				ps = append(ps, p)
			}
		}
		e.Pending = cleanPending(ps)
	case "contact.add_failed":
		e.Short, _ = raw["short"].(string)
		if !shortRe.MatchString(e.Short) {
			return e, false
		}
		name, _ := raw["name"].(string)
		msg, _ := raw["error"].(string)
		e.Name, e.Error = cleanName(name), client.Clean(msg, false)
	case "contact.presence":
		e.Short, _ = raw["contact"].(string)
		e.Online, _ = raw["online"].(bool)
		if !shortRe.MatchString(e.Short) {
			return e, false
		}
	case "chat.message", "chat.sent", "chat.state", "chat.updated":
		var m client.Message
		if !decode(raw["message"], &m) || !shortRe.MatchString(m.Contact) {
			return e, false
		}
		e.Message = &m // Forward cleans it (track)
		name, _ := raw["name"].(string)
		e.Name = cleanName(name)
		e.Unread = int(num(raw["unread"]))
	case "chat.read", "chat.deleted":
		e.Short, _ = raw["contact"].(string)
		e.ID, _ = raw["id"].(string)
		e.Unread = int(num(raw["unread"]))
		if !shortRe.MatchString(e.Short) || (t == "chat.deleted" && !idRe.MatchString(e.ID)) {
			return e, false
		}
	case "chat.read_by", "chat.too_old":
		e.Short, _ = raw["contact"].(string)
		if !shortRe.MatchString(e.Short) {
			return e, false
		}
		e.Lamport = max(num(raw["lamport"]), 0)
		if k, _ := raw["event"].(string); t == "chat.too_old" {
			switch k {
			case "react", "edit", "delete", "read":
				e.Kind = k
			default:
				return e, false
			}
		}
	case "file.offer", "file.started", "file.progress", "file.done", "file.failed":
		e.Transfer, _ = raw["transfer"].(string)
		if !transferRe.MatchString(e.Transfer) {
			return e, false
		}
		e.Direction, _ = raw["direction"].(string)
		if t == "file.offer" {
			e.Direction = "in"
		}
		e.Short, _ = raw["contact"].(string)
		if e.Short != "" && !shortRe.MatchString(e.Short) { // a small file names its sender only when it is done
			return e, false
		}
		name, _ := raw["name"].(string)
		from, _ := raw["from"].(string)
		e.Name, e.From = client.Clean(name, false), cleanName(from)
		e.Size, e.Done, e.Total = num(raw["size"]), num(raw["done"]), num(raw["total"])
	default:
		return e, false
	}
	return e, true
}

// notify shows a system notification for a new message or a file offer while the window is in the background.
// Like the TUI's default it names the contact, never the text: notifications show on the lock screen. A contact
// has one notification for what arrived since it was last read, at most one change every noteEvery.
func (s *Service) notify(e Event) {
	if s.Notify == nil || (s.Focused != nil && s.Focused()) {
		return
	}
	switch e.Type {
	case "chat.message":
		s.notes.add(s.Notify, e)
	case "file.offer":
		s.Notify("offer-"+e.Short+"-"+e.Transfer, cmp.Or(e.From, "A contact")+" wants to send you a file", "Open Beluga to accept or decline.")
	}
}

// noteRe is a notification's id (notify): a contact's messages, or a contact's file offer.
var noteRe = regexp.MustCompile(`^(?:chat-([0-9a-f]{16})|offer-([0-9a-f]{16})-[0-9a-f]+)$`)

// OpenNote answers a click on the notification with that id: the page opens the contact's conversation. An id that
// names no contact opens nothing; the window comes to the front either way (the app does that).
func (s *Service) OpenNote(id string) {
	if m := noteRe.FindStringSubmatch(id); m != nil {
		s.Emit(EventName, Event{Type: NoteOpened, Short: m[1] + m[2]})
	}
}

const noteEvery = 2 * time.Second

// notes are the open notifications about messages, by contact.
type notes struct {
	mu sync.Mutex
	by map[string]*note // guarded by mu
}

type note struct {
	name            string
	messages, files int
	last            time.Time
	waiting         bool // a change will be shown later
}

func (n *note) title() string {
	name := cmp.Or(n.name, "a contact")
	switch {
	case n.messages == 0 && n.files == 1:
		return cmp.Or(n.name, "A contact") + " sent you a file"
	case n.messages == 0:
		return fmt.Sprintf("%d files from %s", n.files, name)
	case n.messages+n.files == 1:
		return "New message from " + name
	}
	return fmt.Sprintf("%d new messages from %s", n.messages+n.files, name)
}

func (ns *notes) add(show func(id, title, body string), e Event) {
	ns.mu.Lock()
	defer ns.mu.Unlock()
	if ns.by == nil {
		ns.by = map[string]*note{}
	}
	key := ""
	if e.Message != nil {
		key = e.Message.Contact
	}
	n := ns.by[key]
	if n == nil {
		n = &note{}
		ns.by[key] = n
	}
	n.name = e.Name
	if e.Message != nil && e.Message.File != nil {
		n.files++
	} else {
		n.messages++
	}
	if n.waiting {
		return
	}
	if wait := noteEvery - time.Since(n.last); wait > 0 {
		n.waiting = true
		time.AfterFunc(wait, func() {
			ns.mu.Lock()
			defer ns.mu.Unlock()
			n.waiting = false
			if ns.by[key] == n { // not read meanwhile
				n.last = time.Now()
				show("chat-"+key, n.title(), "")
			}
		})
		return
	}
	n.last = time.Now()
	show("chat-"+key, n.title(), "")
}

// read forgets what a contact's notification counted.
func (ns *notes) read(contact string) {
	ns.mu.Lock()
	defer ns.mu.Unlock()
	delete(ns.by, contact)
}

// num reads a JSON number (float64 after decoding) as an int64; anything else is 0.
func num(v any) int64 {
	f, ok := v.(float64)
	if !ok || f < 0 || f > 1<<53 {
		return 0
	}
	return int64(f)
}

func cleanContact(c *client.Contact) {
	c.Name = cleanName(c.Name)
	cleanFace(&c.Portrait, &c.Picture)
}

// cleanName is a contact's name as it may be shown: "" for one that draws nothing (only spaces, accents that sit on no
// letter, invisible characters), so the window and the notifications say something that can be seen instead.
func cleanName(s string) string {
	s = client.Clean(s, false)
	for _, r := range s {
		if !unicode.In(r, unicode.M, unicode.Z, unicode.C, unicode.Other_Default_Ignorable_Code_Point) && r != 0x2800 && r != 0xFFFC && r != 0xFFFD {
			return s
		}
	}
	return ""
}

// decode turns an event's JSON object (already a map) into a typed value.
func decode(v any, out any) bool {
	if _, ok := v.(map[string]any); !ok {
		return false
	}
	b, err := json.Marshal(v)
	return err == nil && json.Unmarshal(b, out) == nil
}
