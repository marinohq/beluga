// Package tui is the Beluga terminal app: a client of a node's local API (spec/local-api.md), so it drives the Go
// node and the Python node alike. It never holds protocol state; the node does.
package tui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/marinohq/beluga/beluga-go/internal/client"
)

type focus int

const (
	focusContacts focus = iota
	focusComposer
)

// Model is the root of the TUI.
type Model struct {
	api API
	ev  Events

	width, height int
	focus         focus

	self     string // this node's display name
	contacts []Contact
	sel      int
	hist     map[string][]Message // by contact short ID
	loaded   map[string]bool
	unread   map[string]int

	vp     viewport.Model
	ta     textarea.Model
	status string // last error or notice, shown in the status line
	stream bool   // the event stream is live
	theme  Theme
	st     styles

	ov      overlay // open dialog, or nil
	hover   string  // ID of the clickable layer under the mouse
	mouse   bool
	clock12 bool
	coff    int    // first visible contact row
	cfgPath string // where Settings saves tui.toml ("" = don't save)

	toasts       []toast
	toastSeq     int
	transfers    map[string]transfer // file transfers in progress, by transfer ID
	offers       []offer             // incoming file offers waiting for a dialog
	background   bool                // the terminal window is not focused
	notifyMode   string              // "off", "app", "desktop"
	notifyText   bool
	km           Keymap
	keyOverrides map[string][]string // the user's [keys] table, kept when Settings saves
	sidebar      string              // "normal", "narrow", "hidden"
}

type transfer struct {
	name, dir   string // dir: "in" or "out"
	done, total int64
}

// Options configure a Model.
type Options struct {
	Theme      Theme
	Clock12    bool
	NoMouse    bool
	ConfigPath string // tui.toml, written by Settings → Save
	Notify     string // "off", "app" (default), "desktop"
	NotifyText bool
	Keymap     Keymap // zero value: the default preset
	Sidebar    string // "normal" (default), "narrow", "hidden"
	// KeyOverrides is the [keys] table the keymap was built with, written back when Settings saves.
	KeyOverrides map[string][]string
}

// New builds the model. ev may be nil (no live events).
func New(a API, ev Events, opt Options) Model {
	ta := textarea.New()
	ta.Placeholder = "type a message…"
	ta.ShowLineNumbers = false
	ta.Prompt = " "
	ta.CharLimit = 4000
	ta.KeyMap.InsertNewline = key.NewBinding(key.WithKeys("alt+enter", "shift+enter"))
	return Model{
		api: a, ev: ev, focus: focusContacts,
		hist: map[string][]Message{}, loaded: map[string]bool{}, unread: map[string]int{},
		vp: viewport.New(), ta: ta, stream: ev != nil, theme: opt.Theme, st: newStyles(opt.Theme),
		mouse: !opt.NoMouse, clock12: opt.Clock12, cfgPath: opt.ConfigPath,
		transfers: map[string]transfer{}, notifyMode: cmpOr(opt.Notify, "app"), notifyText: opt.NotifyText,
		km: opt.Keymap, keyOverrides: opt.KeyOverrides, sidebar: cmpOr(opt.Sidebar, "normal"),
	}
}

type (
	infoMsg     struct{ name string }
	contactsMsg []Contact
	historyMsg  struct {
		short string
		msgs  []Message
	}
	sentMsg Message
	errMsg  struct{ err error }
)

func loadInfo(a API) tea.Cmd {
	return func() tea.Msg {
		var r struct {
			Name string `json:"name"`
		}
		if err := a.Call("node.info", nil, &r); err != nil {
			return errMsg{err}
		}
		return infoMsg{r.Name}
	}
}

func loadContacts(a API) tea.Cmd {
	return func() tea.Msg {
		var r struct {
			Contacts []Contact `json:"contacts"`
		}
		if err := a.Call("contact.list", nil, &r); err != nil {
			return errMsg{err}
		}
		return contactsMsg(r.Contacts)
	}
}

func loadHistory(a API, short string) tea.Cmd {
	return func() tea.Msg {
		ms, err := client.History(a, short)
		if err != nil {
			return errMsg{err}
		}
		return historyMsg{short, ms}
	}
}

func send(a API, short, text string) tea.Cmd {
	return func() tea.Msg {
		var m Message
		if err := a.Call("chat.send", map[string]any{"contact": short, "text": text}, &m); err != nil {
			return errMsg{err}
		}
		return sentMsg(m)
	}
}

// Init loads the node's name and contacts and starts reading events.
func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{loadInfo(m.api), loadContacts(m.api), textarea.Blink}
	if m.ev != nil {
		cmds = append(cmds, waitEvent(m.ev))
	}
	return tea.Batch(cmds...)
}

func (m Model) selected() (Contact, bool) {
	if m.sel < 0 || m.sel >= len(m.contacts) {
		return Contact{}, false
	}
	return m.contacts[m.sel], true
}

// Update handles one message.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.layout()
		m.refresh(false)
		return m, nil
	case tea.KeyPressMsg:
		if m.ov != nil {
			switch msg.String() {
			case "ctrl+c":
			case "f1", "f2", "f3", "f4", "f5", "ctrl+p", "f10":
				target := map[string]string{"f1": "menu:help", "f2": "menu:invite", "f3": "menu:add", "f4": "menu:settings", "f5": "menu:actions", "ctrl+p": "menu:actions", "f10": "menu:quit"}[msg.String()]
				if same := map[string]string{"menu:help": "tui.helpOverlay", "menu:invite": "*tui.inviteOverlay", "menu:add": "*tui.addOverlay", "menu:settings": "*tui.settingsOverlay", "menu:actions": "*tui.paletteOverlay"}[target]; same == fmt.Sprintf("%T", m.ov) {
					return m, m.ov.key(&m, msg) // the same key again closes it, as before
				}
				return m.click(target) // another F-key switches straight to that dialog
			default:
				return m, m.ov.key(&m, msg)
			}
		}
		return m.key(msg)
	case tea.MouseMotionMsg:
		m.hover = m.scene().Hit(msg.Mouse().X, msg.Mouse().Y).ID()
		return m, nil
	case tea.MouseClickMsg:
		if msg.Mouse().Button != tea.MouseLeft {
			return m, nil
		}
		return m.click(m.scene().Hit(msg.Mouse().X, msg.Mouse().Y).ID())
	case tea.MouseWheelMsg:
		return m.wheel(msg)
	case noticeMsg:
		return m, m.notify(lvlOK, string(msg))
	case toastExpiredMsg:
		m.dismiss(msg.id)
		return m, nil
	case tea.FocusMsg:
		m.background = false
		return m, nil
	case tea.BlurMsg:
		m.background = true
		return m, nil
	case verifiedMsg:
		if msg.err != nil {
			return m, m.notify(lvlErr, friendly(msg.err))
		}
		word := "is verified"
		if !msg.verified {
			word = "is no longer marked verified"
		}
		return m, tea.Batch(loadContacts(m.api), m.notify(lvlOK, clean(msg.name, false)+" "+word))
	case removedMsg:
		if msg.err != nil {
			return m, m.notify(lvlErr, friendly(msg.err))
		}
		return m, m.notify(lvlOK, "Removed "+clean(msg.name, false))
	case fileSentMsg:
		if msg.err != nil {
			return m, m.notify(lvlErr, "Couldn't send "+clean(msg.name, false)+": "+strings.TrimPrefix(msg.err.Error(), "node: "))
		}
		if msg.waiting {
			return m, m.notify(lvlInfo, clean(msg.name, false)+" waits: it goes when your contact is back")
		}
		return m, m.notify(lvlOK, "Sent "+clean(msg.name, false))
	case acceptedMsg:
		if msg.err != nil {
			return m, m.notify(lvlErr, friendly(msg.err))
		}
		if msg.accept {
			return m, m.notify(lvlInfo, "Receiving "+clean(msg.name, false)+"…")
		}
		return m, m.notify(lvlInfo, "Declined "+clean(msg.name, false))
	case infoMsg:
		m.self = clean(msg.name, false)
		return m, nil
	case contactsMsg:
		cur, _ := m.selected()
		m.contacts = []Contact(msg)
		for _, c := range m.contacts { // the node keeps the counts; openSelected clears the open one
			m.unread[c.Short] = c.Unread
		}
		m.sel = 0
		for i, c := range m.contacts {
			if c.Short == cur.Short {
				m.sel = i
			}
		}
		if len(m.contacts) > 0 && m.focus == focusContacts && cur.Short == "" {
			m.focus = focusComposer
			m.ta.Focus()
		}
		return m, m.openSelected()
	case historyMsg:
		m.hist[msg.short] = msg.msgs
		m.loaded[msg.short] = true
		m.refresh(true)
		return m, nil
	case sentMsg:
		m.upsert(Message(msg))
		m.refresh(true)
		return m, nil
	case errMsg:
		return m, m.notify(lvlErr, friendly(msg.err))
	case inviteMsg, addedMsg, tea.PasteMsg, safetyMsg, qrInviteMsg:
		if m.ov != nil {
			return m, m.ov.msg(&m, msg)
		}
		if p, ok := msg.(tea.PasteMsg); ok && m.focus == focusComposer {
			var cmd tea.Cmd
			m.ta, cmd = m.ta.Update(p)
			return m, cmd
		}
		return m, nil
	case eventMsg:
		cmd := m.event(msg)
		return m, tea.Batch(cmd, waitEvent(m.ev))
	case eventsClosedMsg:
		m.stream = false
		m.status = "lost the connection to the node; restart beluga-tui once belugad runs again"
		return m, nil
	}
	if m.focus == focusComposer {
		var cmd tea.Cmd
		m.ta, cmd = m.ta.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m Model) key(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := k.String()
	switch key { // fixed in every keymap: the menu bar shows them
	case "ctrl+c", "f10":
		return m, tea.Quit
	case "f1", "f2", "f3", "f4", "f5":
		return m.click("menu:" + map[string]string{"f1": "help", "f2": "invite", "f3": "add", "f4": "settings", "f5": "actions"}[key])
	}
	ctx := ctxContacts
	if m.focus == focusComposer {
		ctx = ctxComposer
	}
	act := m.km.action(ctx, key)
	if ctx == ctxComposer && k.Text != "" && k.Mod&^tea.ModShift == 0 {
		act = "" // in the message box a printable key is always text ("see you: 8pm" must not open the palette)
	}
	switch act {
	case "palette":
		return m.click("menu:actions")
	case "focus":
		m.toggleFocus()
		return m, nil
	case "scroll_up", "scroll_down":
		var cmd tea.Cmd
		m.vp, cmd = m.vp.Update(tea.KeyPressMsg{Code: map[bool]rune{true: tea.KeyPgUp, false: tea.KeyPgDown}[m.km.action(ctx, key) == "scroll_up"]})
		return m, cmd
	case "sidebar":
		m.cycleSidebar()
		return m, nil
	case "quit":
		return m, tea.Quit
	case "up":
		return m.move(-1)
	case "down":
		return m.move(1)
	case "top":
		return m.moveTo(0)
	case "bottom":
		return m.moveTo(len(m.contacts) - 1)
	case "open", "write":
		if len(m.contacts) > 0 {
			m.toggleFocus()
		}
		return m, nil
	case "back":
		m.toggleFocus()
		return m, nil
	case "send":
		text := strings.TrimSpace(m.ta.Value())
		c, ok := m.selected()
		if text == "" || !ok {
			return m, nil
		}
		m.ta.Reset()
		m.status = ""
		return m, send(m.api, c.Short, text)
	}
	if ctx == ctxContacts {
		return m, nil
	}
	var cmd tea.Cmd
	m.ta, cmd = m.ta.Update(k)
	return m, cmd
}

func (m Model) moveTo(i int) (tea.Model, tea.Cmd) {
	if len(m.contacts) == 0 {
		return m, nil
	}
	m.sel = max(0, min(i, len(m.contacts)-1))
	return m, m.openSelected()
}

// sidebar modes: the contact list normal, narrow, or hidden (more room for the conversation).
var sidebarModes = []string{"normal", "narrow", "hidden"}

func (m *Model) cycleSidebar() {
	i := slices.Index(sidebarModes, m.sidebar)
	m.sidebar = sidebarModes[(i+1)%len(sidebarModes)]
	m.layout()
	m.refresh(false)
}

func (m *Model) toggleFocus() {
	if m.focus == focusContacts {
		m.focus = focusComposer
		m.ta.Focus()
	} else {
		m.focus = focusContacts
		m.ta.Blur()
	}
}

func (m Model) move(d int) (tea.Model, tea.Cmd) {
	if len(m.contacts) == 0 {
		return m, nil
	}
	m.sel = (m.sel + d + len(m.contacts)) % len(m.contacts)
	return m, m.openSelected()
}

// ownsOverlay reports whether a clickable ID belongs to the open dialog.
func ownsOverlay(id string) bool {
	if id == "overlay" {
		return true
	}
	for _, p := range []string{"ov:", "theme:", "set:", "field:", "pal:"} {
		if strings.HasPrefix(id, p) {
			return true
		}
	}
	return false
}

// leaveOverlay closes the open dialog when the user moves on to something else (a click outside it, another F-key):
// like Cancel, except that a previewed theme stays for the session and a file offer keeps waiting.
func (m *Model) leaveOverlay() tea.Cmd {
	ov := m.ov
	m.ov = nil
	switch o := ov.(type) {
	case *settingsOverlay:
		if m.theme.Name != o.orig.Name || m.clock12 != o.origClk || m.notifyMode != o.origNot || m.notifyText != o.origTxt {
			return m.notify(lvlInfo, "Settings changed for now. Open Settings and click Save to keep them.")
		}
	case *fileOfferOverlay:
		m.offers = append([]offer{o.o}, m.offers...)
		return m.notify(lvlWarn, clean(o.o.from, false)+"'s file is still waiting. Click here to answer.")
	}
	return nil
}

// click acts on the clickable layer with this ID (see scene). A click outside an open dialog closes it and then
// does what was clicked, so the user is never stuck in a dialog.
func (m Model) click(id string) (tea.Model, tea.Cmd) {
	var pre tea.Cmd
	if m.ov != nil {
		if ownsOverlay(id) {
			return m, m.ov.click(&m, id)
		}
		pre = m.leaveOverlay()
		if id == "" || id == "contacts" || id == "chat" {
			return m, pre
		}
	}
	next, cmd := m.clickBase(id)
	return next, tea.Batch(pre, cmd)
}

func (m Model) clickBase(id string) (tea.Model, tea.Cmd) {
	switch {
	case id == "menu:help":
		m.ov = helpOverlay{}
	case id == "menu:invite":
		m.ov = &inviteOverlay{}
		return m, createInvite(m.api)
	case id == "menu:add":
		o := newAdd()
		m.ov = o
		return m, textinput.Blink
	case id == "menu:settings":
		m.ov = newSettings(&m)
	case id == "menu:quit":
		return m, tea.Quit
	case id == "menu:actions":
		m.ov = newPalette(&m)
		return m, textinput.Blink
	case strings.HasPrefix(id, "chat:"):
		c, ok := m.selected()
		if !ok {
			return m, nil
		}
		switch id {
		case "chat:file":
			m.ov = newSendFile(c)
			return m, textinput.Blink
		case "chat:verify":
			m.ov = &verifyOverlay{c: c}
			return m, loadSafety(m.api, c.Short)
		case "chat:remove":
			m.ov = &removeOverlay{c: c}
		}
	case strings.HasPrefix(id, "toast:"):
		var tid int
		_, _ = fmt.Sscanf(id, "toast:%d", &tid)
		for _, t := range m.toasts {
			if t.id == tid && t.contact != "" {
				for i, c := range m.contacts {
					if c.Short == t.contact {
						m.sel = i
						if m.focus != focusComposer {
							m.toggleFocus()
						}
					}
				}
			}
		}
		m.dismiss(tid)
		if len(m.offers) > 0 {
			m.nextOffer()
		}
		return m, m.openSelected()
	case strings.HasPrefix(id, "contact:"):
		i, err := strconv.Atoi(strings.TrimPrefix(id, "contact:"))
		if err != nil || i >= len(m.contacts) {
			return m, nil
		}
		m.sel = i
		if m.focus != focusComposer {
			m.toggleFocus()
		}
		return m, m.openSelected()
	case id == "composer":
		if m.focus != focusComposer && len(m.contacts) > 0 {
			m.toggleFocus()
		}
	case id == "send":
		if m.focus != focusComposer {
			m.toggleFocus()
		}
		return m.key(tea.KeyPressMsg{Code: tea.KeyEnter})
	}
	return m, nil
}

func (m Model) wheel(w tea.MouseWheelMsg) (tea.Model, tea.Cmd) {
	if m.ov != nil {
		return m, m.ov.msg(&m, w)
	}
	if w.Mouse().X < m.sidebarWidth() {
		switch w.Mouse().Button {
		case tea.MouseWheelUp:
			m.coff = max(0, m.coff-1)
		case tea.MouseWheelDown:
			m.coff = max(0, min(len(m.contacts)-m.contactRows(), m.coff+1))
		}
		return m, nil
	}
	var cmd tea.Cmd
	m.vp, cmd = m.vp.Update(w)
	return m, cmd
}

// setTheme switches the theme at once (Settings previews this way).
func (m *Model) setTheme(t Theme) {
	m.theme, m.st = t, newStyles(t)
	m.refresh(false)
}

type noticeMsg string

// saveSettings writes the current theme and clock to tui.toml.
func (m Model) saveSettings() tea.Cmd {
	path, cfg := m.cfgPath, Config{Version: ConfigVersion, Theme: m.theme.Name, Clock: "24h", Notify: m.notifyMode,
		NotifyText: m.notifyText, Keymap: m.km.Preset, Keys: m.keyOverrides, Sidebar: m.sidebar}
	if m.clock12 {
		cfg.Clock = "12h"
	}
	if !m.mouse {
		off := false
		cfg.Mouse = &off
	}
	return func() tea.Msg {
		if path == "" {
			return noticeMsg("settings applied for this session")
		}
		if err := SaveConfig(path, cfg); err != nil {
			return errMsg{err}
		}
		return noticeMsg("settings saved to " + path)
	}
}

// openSelected clears the selected contact's unread count and loads its history once.
func (m *Model) openSelected() tea.Cmd {
	c, ok := m.selected()
	if !ok {
		m.refresh(false)
		return nil
	}
	delete(m.unread, c.Short)
	if m.sel < m.coff {
		m.coff = m.sel
	} else if m.sel >= m.coff+m.contactRows() {
		m.coff = m.sel - m.contactRows() + 1
	}
	m.refresh(true)
	if m.loaded[c.Short] {
		return markRead(m.api, c.Short)
	}
	return tea.Batch(loadHistory(m.api, c.Short), markRead(m.api, c.Short))
}

// markRead tells the node that the user sees a conversation, so its other apps and the next start know. Best effort: an
// older node doesn't know the call.
func markRead(a API, short string) tea.Cmd {
	return func() tea.Msg {
		_ = a.Call("chat.read", map[string]any{"contact": short}, nil)
		return nil
	}
}

// upsert adds a message to its conversation, or replaces the one with the same ID (a state change).
func (m *Model) upsert(msg Message) {
	h := m.hist[msg.Contact]
	if i := slices.IndexFunc(h, func(x Message) bool { return x.ID == msg.ID }); i >= 0 {
		h[i] = msg
		return
	}
	m.hist[msg.Contact] = append(h, msg)
}

func (m *Model) event(e eventMsg) tea.Cmd {
	typ, _ := e["type"].(string)
	switch typ {
	case "contact.added", "contact.removed":
		return loadContacts(m.api)
	case "contact.presence":
		short, _ := e["contact"].(string)
		on, _ := e["online"].(bool)
		for i := range m.contacts {
			if m.contacts[i].Short == short {
				m.contacts[i].Online = on
				m.contacts[i].Route, _ = e["route"].(string)
			}
		}
	case "contact.route":
		short, _ := e["contact"].(string)
		for i := range m.contacts {
			if m.contacts[i].Short == short {
				m.contacts[i].Route, _ = e["route"].(string)
			}
		}
	case "chat.message", "chat.sent", "chat.state":
		msg, ok := decodeMessage(e["message"])
		if !ok {
			return nil
		}
		m.upsert(msg)
		c, _ := m.selected()
		if typ == "chat.message" && msg.Contact != c.Short {
			m.unread[msg.Contact]++
		}
		m.refresh(msg.Contact == c.Short && m.vp.AtBottom())
		if typ == "chat.message" {
			notice := m.newMessage(msg, e)
			if msg.Contact == c.Short {
				return tea.Batch(notice, markRead(m.api, c.Short))
			}
			return notice
		}
	case "chat.read", "chat.deleted": // another app of this node
		short, _ := e["contact"].(string)
		n, _ := e["unread"].(float64)
		m.unread[short] = int(n)
		if id, _ := e["id"].(string); typ == "chat.deleted" {
			m.hist[short] = slices.DeleteFunc(m.hist[short], func(x Message) bool { return x.ID == id })
		}
		c, _ := m.selected()
		m.refresh(short == c.Short && m.vp.AtBottom())
	case "file.offer":
		str := func(k string) string { s, _ := e[k].(string); return s }
		size, _ := e["size"].(float64)
		o := offer{transfer: str("transfer"), contact: str("contact"), from: cmpOr(str("from"), str("contact")), name: str("name"), size: int64(size)}
		m.offers = append(m.offers, o)
		if m.ov == nil {
			m.nextOffer()
			return m.desktop("File from "+o.from, clean(o.name, false))
		}
		return tea.Batch(m.notify(lvlWarn, clean(o.from, false)+" wants to send you a file. Click here to answer."),
			m.desktop("File from "+o.from, clean(o.name, false)))
	case "file.progress":
		str := func(k string) string { s, _ := e[k].(string); return s }
		done, _ := e["done"].(float64)
		total, _ := e["total"].(float64)
		t := m.transfers[str("transfer")] // the name is known from the offer (incoming) or stays "file"
		t.dir, t.done, t.total = str("direction"), int64(done), int64(total)
		m.transfers[str("transfer")] = t
	case "file.done":
		str := func(k string) string { s, _ := e[k].(string); return s }
		delete(m.transfers, str("transfer"))
		if str("direction") == "in" {
			return m.notify(lvlOK, "Received "+clean(str("name"), false)+" → "+clean(str("path"), false))
		}
	case "file.failed":
		str := func(k string) string { s, _ := e[k].(string); return s }
		delete(m.transfers, str("transfer"))
		if str("direction") == "in" {
			return m.notify(lvlWarn, "A file transfer stopped (declined or interrupted)")
		}
	}
	return nil
}

// newMessage notifies about an incoming message: a toast unless that conversation is on screen, and a desktop
// notification while the window is in the background (if enabled).
func (m *Model) newMessage(msg Message, e eventMsg) tea.Cmd {
	if m.notifyMode == "off" {
		return nil
	}
	name, _ := e["name"].(string)
	name = clean(cmpOr(name, msg.Contact), false)
	c, _ := m.selected()
	var cmds []tea.Cmd
	// A file already has its own notice (file.done), with where it was saved.
	if msg.File == nil && (msg.Contact != c.Short || m.background) {
		text := clean(msg.Text, false)
		if lipgloss.Width(text) > 60 {
			text = truncate(text, 60)
		}
		cmds = append(cmds, m.notifyAbout(lvlInfo, name+": "+text, msg.Contact))
	}
	title, body := m.noticeFor(msg, name)
	cmds = append(cmds, m.desktop(title, body))
	return tea.Batch(cmds...)
}

// noticeFor words the desktop notification for an incoming message: the content only if the user asked for it.
func (m *Model) noticeFor(msg Message, name string) (title, body string) {
	title = "New message from " + name
	if msg.File != nil {
		title = name + " sent a file"
	}
	if m.notifyText {
		body = clean(msg.Body(), false)
	}
	return title, body
}

// desktop sends a desktop notification while the window is in the background, if the user enabled them.
func (m *Model) desktop(title, body string) tea.Cmd {
	if m.notifyMode != "desktop" || !m.background {
		return nil
	}
	return tea.Raw(desktopSeq(title, body))
}

// transfersLine summarises transfers in progress for the status line.
func (m Model) transfersLine() string {
	if len(m.transfers) == 0 {
		return ""
	}
	var parts []string
	for _, t := range m.transfers {
		arrow := "↓"
		if t.dir == "out" {
			arrow = "↑"
		}
		label := t.name
		if label == "" {
			label = "file"
		}
		parts = append(parts, arrow+" "+clean(label, false)+" "+progressBar(t.done, t.total, 10))
	}
	slices.Sort(parts)
	return strings.Join(parts, "  ") + " "
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func decodeMessage(v any) (Message, bool) {
	raw, ok := v.(map[string]any)
	if !ok {
		return Message{}, false
	}
	str := func(k string) string { s, _ := raw[k].(string); return s }
	at, _ := raw["sent_at_ms"].(float64)
	out, _ := raw["outgoing"].(bool)
	return Message{ID: str("id"), Contact: str("contact"), Outgoing: out, Text: str("text"), SentAtMS: client.BoundMS(at), State: str("state")}, str("id") != ""
}

// friendly turns an API error into a status line; node errors are already written for people.
func friendly(err error) string {
	return fmt.Sprintf("error: %v", err)
}
