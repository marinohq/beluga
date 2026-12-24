package tui

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Plain mode (--plain, or accessible = true in tui.toml) is the terminal app for screen readers and minimal
// terminals: no full-screen drawing, no boxes, no redraws, no colour. It prints one line when something happens and
// reads one line at a time. Text from contacts is cleaned exactly as in the full app.

type plain struct {
	api API
	out io.Writer
	mu  sync.Mutex // serialises output from the event reader and the command loop

	st     sync.Mutex // guards the fields below, shared by the event reader and the command loop
	cur    Contact    // who a typed line goes to
	offers []offer    // incoming file offers, answered by number
	pct    map[string]int
	byName map[string]Contact
}

func (p *plain) current() Contact {
	p.st.Lock()
	defer p.st.Unlock()
	return p.cur
}

func (p *plain) setCurrent(c Contact) {
	p.st.Lock()
	p.cur = c
	p.st.Unlock()
}

// nameOf returns a contact's display name by short ID.
func (p *plain) nameOf(short string) string {
	p.st.Lock()
	defer p.st.Unlock()
	for _, c := range p.byName {
		if c.Short == short {
			return clean(c.Name, false)
		}
	}
	return short
}

// RunPlain runs plain mode until /quit, end of input, or the event stream ends.
func RunPlain(a API, ev Events, in io.Reader, out io.Writer) error {
	p := &plain{api: a, out: out, pct: map[string]int{}, byName: map[string]Contact{}}
	var info struct {
		Name string `json:"name"`
	}
	_ = a.Call("node.info", nil, &info)
	p.say("Beluga, plain mode. You are %s. Type /help for commands; anything else is a message.", cmpOr(clean(info.Name, false), "unnamed"))
	p.contacts(true)
	if ev != nil {
		go p.events(ev)
	}
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 64*1024), 64*1024)
	for sc.Scan() {
		if quit := p.line(strings.TrimSpace(sc.Text())); quit {
			return nil
		}
	}
	return sc.Err()
}

func (p *plain) say(format string, args ...any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	_, _ = fmt.Fprintf(p.out, format+"\n", args...)
}

func (p *plain) contacts(announce bool) []Contact {
	var r struct {
		Contacts []Contact `json:"contacts"`
	}
	if err := p.api.Call("contact.list", nil, &r); err != nil {
		p.say("error: %v", err)
		return nil
	}
	p.st.Lock()
	p.byName = map[string]Contact{}
	for _, c := range r.Contacts {
		p.byName[strings.ToLower(clean(c.Name, false))] = c
	}
	if p.cur.Short == "" && len(r.Contacts) > 0 {
		p.cur = r.Contacts[0]
	}
	cur := p.cur
	p.st.Unlock()
	if announce {
		switch {
		case len(r.Contacts) == 0:
			p.say("No contacts yet. Type /invite to make a link for a friend, or /add and the link a friend sent you.")
		case cur.Short != "":
			p.say("You have %d contacts. Messages go to %s (change with /to NAME).", len(r.Contacts), clean(cur.Name, false))
		}
	}
	return r.Contacts
}

func (p *plain) find(name string) (Contact, bool) {
	p.contacts(false)
	want := strings.ToLower(strings.TrimSpace(name))
	p.st.Lock()
	c, ok := p.byName[want]
	if !ok && want != "" { // else a unique start of a name, or of a Beluga ID (4+ characters)
		var hits []Contact
		for n, x := range p.byName {
			if strings.HasPrefix(n, want) || (len(want) >= 4 && strings.HasPrefix(x.Short, want)) {
				hits = append(hits, x)
			}
		}
		if len(hits) == 1 {
			c, ok = hits[0], true
		}
	}
	p.st.Unlock()
	if !ok {
		p.say("No contact called %q. Type /contacts to see them.", name)
	}
	return c, ok
}

const plainHelp = `Commands:
  /contacts            list contacts, with online or offline
  /to NAME             send your next messages to NAME
  /history             the last messages with the current contact
  /invite              make a one-time invite link for a friend
  /add LINK [NAME]     add a contact from the link they sent you
  /verify NAME         show the safety number to compare; /verify NAME yes once it matches
  /remove NAME yes     remove a contact and your conversation
  /file PATH           send a file to the current contact
  /accept N, /decline N   answer file offer number N
  /quit                leave (your node keeps running)
Anything that doesn't start with / is a message to the current contact.`

// line handles one input line and reports whether to quit.
func (p *plain) line(s string) bool {
	if s == "" {
		return false
	}
	if !strings.HasPrefix(s, "/") {
		p.send(s)
		return false
	}
	cmd, arg, _ := strings.Cut(s[1:], " ")
	arg = strings.TrimSpace(arg)
	switch cmd {
	case "quit", "q", "exit":
		return true
	case "help", "h", "?":
		p.say("%s", plainHelp)
	case "contacts", "c":
		for _, c := range p.contacts(false) {
			state := "offline"
			if c.Online {
				state = "online" + routeWords(c.Route)
			}
			mark := ""
			if c.Verified {
				mark = ", verified"
			}
			p.say("  %s (%s%s)", clean(c.Name, false), state, mark)
		}
	case "to":
		if c, ok := p.find(arg); ok {
			p.setCurrent(c)
			p.say("Messages now go to %s.", clean(c.Name, false))
		}
	case "history":
		p.history()
	case "invite":
		var r struct {
			URI string `json:"uri"`
		}
		if err := p.api.Call("invite.create", map[string]any{"ttl_s": 86400}, &r); err != nil {
			p.say("error: %v", err)
			return false
		}
		p.say("Invite link (works once, for 24 hours). Send it to one friend over a chat you trust:\n%s", r.URI)
	case "add":
		link, name, _ := strings.Cut(arg, " ")
		var c Contact
		if err := longCall(p.api, "contact.add", map[string]any{"uri": link, "name": strings.TrimSpace(name)}, &c); err != nil {
			p.say("Couldn't add: %v", err)
			return false
		}
		p.setCurrent(c)
		p.say("Added %s. Messages now go to them. To be sure it's really them: /verify %s", clean(c.Name, false), clean(c.Name, false))
	case "verify":
		p.verify(arg)
	case "remove":
		name, yes := strings.CutSuffix(arg, " yes")
		c, ok := p.find(name)
		if !ok {
			return false
		}
		if !yes {
			p.say("This deletes %s and your conversation. To do it, type: /remove %s yes", clean(c.Name, false), clean(c.Name, false))
			return false
		}
		if err := p.api.Call("contact.remove", map[string]any{"contact": c.Short}, nil); err != nil {
			p.say("error: %v", err)
			return false
		}
		if p.current().Short == c.Short {
			p.setCurrent(Contact{})
		}
		p.say("Removed %s.", clean(c.Name, false))
	case "file":
		p.file(arg)
	case "accept", "decline":
		p.answer(arg, cmd == "accept")
	default:
		p.say("Unknown command /%s. Type /help.", cmd)
	}
	return false
}

func (p *plain) send(text string) {
	cur := p.current()
	if cur.Short == "" {
		p.say("Nobody to send to yet: /to NAME, or /invite to add someone.")
		return
	}
	var m Message
	if err := p.api.Call("chat.send", map[string]any{"contact": cur.Short, "text": text}, &m); err != nil {
		p.say("Not sent: %v", err)
		return
	}
	if m.State == "pending" {
		p.say("%s is offline. The message will go when they're back.", clean(cur.Name, false))
	}
}

func (p *plain) history() {
	cur := p.current()
	if cur.Short == "" {
		p.say("No current contact.")
		return
	}
	var r struct {
		Messages []Message `json:"messages"`
	}
	if err := p.api.Call("chat.history", map[string]any{"contact": cur.Short, "limit": 20}, &r); err != nil {
		p.say("error: %v", err)
		return
	}
	msgs := r.Messages[max(0, len(r.Messages)-20):]
	if len(msgs) == 0 {
		p.say("No messages with %s yet.", clean(cur.Name, false))
	}
	for _, m := range msgs {
		who := clean(cur.Name, false)
		if m.Outgoing {
			who = "me"
		}
		p.say("[%s] %s: %s%s", time.UnixMilli(m.SentAtMS).Format("Jan 2 15:04"), who, clean(m.Body(), false), m.StateNote())
	}
}

func (p *plain) verify(arg string) {
	name, yes := strings.CutSuffix(arg, " yes")
	c, ok := p.find(name)
	if !ok {
		return
	}
	if yes {
		if err := p.api.Call("contact.verify", map[string]any{"contact": c.Short, "verified": true}, nil); err != nil {
			p.say("error: %v", err)
			return
		}
		p.say("%s is verified.", clean(c.Name, false))
		return
	}
	var r struct {
		Number string `json:"safety_number"`
	}
	if err := p.api.Call("contact.safety", map[string]any{"contact": c.Short}, &r); err != nil {
		p.say("error: %v", err)
		return
	}
	p.say("Safety number with %s: %s", clean(c.Name, false), r.Number)
	p.say("Compare it with them in person or on a call. If every digit matches, type: /verify %s yes", clean(c.Name, false))
}

func (p *plain) file(arg string) {
	cur := p.current()
	if cur.Short == "" {
		p.say("No current contact: /to NAME first.")
		return
	}
	path := filePath(arg)
	fi, err := os.Stat(path)
	if err != nil || fi.IsDir() {
		p.say("Can't send %q: not a file.", arg)
		return
	}
	abs, _ := filepath.Abs(path)
	name, to := filepath.Base(abs), cur
	p.say("Sending %s to %s…", name, clean(to.Name, false))
	go func() { // file.send waits for the transfer; the prompt stays usable meanwhile
		var r struct {
			State string `json:"state"`
		}
		if err := longCall(p.api, "file.send", map[string]any{"contact": to.Short, "path": abs, "clean": true}, &r); err != nil {
			p.say("Couldn't send %s: %v", name, err)
			return
		}
		if r.State == "waiting" {
			p.say("%s is offline. %s will go when they're back.", clean(to.Name, false), name)
			return
		}
		p.say("Sent %s to %s.", name, clean(to.Name, false))
	}()
}

func (p *plain) answer(arg string, accept bool) {
	var n int
	p.st.Lock()
	offers := p.offers
	p.st.Unlock()
	if _, err := fmt.Sscanf(arg, "%d", &n); err != nil || n < 1 || n > len(offers) {
		p.say("Which offer? Type /accept N with the number from the offer.")
		return
	}
	o := offers[n-1]
	if err := p.api.Call("file.accept", map[string]any{"transfer": o.transfer, "accept": accept}, nil); err != nil {
		p.say("error: %v", err)
		return
	}
	if accept {
		p.say("Receiving %s…", clean(o.name, false))
	} else {
		p.say("Declined %s.", clean(o.name, false))
	}
}

// events prints what happens, one line each; progress only at 25 % steps, so a screen reader isn't flooded.
func (p *plain) events(ev Events) {
	for {
		e, err := ev.Next()
		if err != nil {
			p.say("Lost the connection to the node.")
			return
		}
		str := func(k string) string { s, _ := e[k].(string); return s }
		name := p.nameOf
		switch str("type") {
		case "chat.message":
			m, ok := decodeMessage(e["message"])
			if ok {
				p.say("%s: %s", cmpOr(clean(str("name"), false), name(m.Contact)), clean(m.Text, false))
			}
		case "chat.state":
			if m, ok := decodeMessage(e["message"]); ok && m.State == "delivered" {
				p.say("Delivered to %s.", name(m.Contact))
			}
		case "contact.presence":
			state := "offline"
			if on, _ := e["online"].(bool); on {
				state = "online"
			}
			p.say("%s is %s.", name(str("contact")), state)
		case "contact.added":
			p.contacts(false)
		case "file.offer":
			size, _ := e["size"].(float64)
			p.st.Lock()
			p.offers = append(p.offers, offer{transfer: str("transfer"), contact: str("contact"), from: str("from"), name: str("name"), size: int64(size)})
			n := len(p.offers)
			p.st.Unlock()
			p.say("%s wants to send you %s (%s). Type /accept %d or /decline %d.", cmpOr(clean(str("from"), false), name(str("contact"))),
				clean(str("name"), false), humanSize(int64(size)), n, n)
		case "file.progress":
			done, _ := e["done"].(float64)
			total, _ := e["total"].(float64)
			if total > 0 {
				step := int(done/total*4) * 25
				p.st.Lock()
				report := step > p.pct[str("transfer")] && step < 100
				if report {
					p.pct[str("transfer")] = step
				}
				p.st.Unlock()
				if report {
					p.say("File transfer %d%%.", step)
				}
			}
		case "file.done":
			if str("direction") == "in" {
				p.say("Received %s, saved as %s.", clean(str("name"), false), clean(str("path"), false))
			}
		case "file.failed":
			p.say("A file transfer stopped (declined or interrupted).")
		}
	}
}
