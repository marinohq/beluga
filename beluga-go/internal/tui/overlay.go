package tui

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// An overlay is a dialog drawn over the screen. Lines with an ID are clickable rows; buttons sit on the last line.
type overlay interface {
	title() string
	lines(m Model, width int) []line
	buttons() []btn
	key(m *Model, k tea.KeyPressMsg) tea.Cmd
	click(m *Model, id string) tea.Cmd
	msg(m *Model, msg tea.Msg) tea.Cmd // pastes, results of its own commands, wheel
}

type line struct{ text, id string }
type btn struct{ id, label string }

const overlayWidth = 64

// overlayBox returns the dialog's size and position for the window.
func (m Model) overlayGeom() (x, y, w, h int, ls []line) {
	w = min(overlayWidth, m.width-4)
	if wd, ok := m.ov.(wider); ok {
		w = min(wd.width(m), m.width-2)
	}
	ls = wrapLines(m.ov.lines(m, w-4), w-4)
	h = len(ls) + 6 // border, title, blank, …lines…, blank, buttons, border
	h = min(h, m.height-2)
	return (m.width - w) / 2, max(1, (m.height-h)/2), w, h, ls
}

func (m Model) overlayLayers() []*lipgloss.Layer {
	x, y, w, h, ls := m.overlayGeom()
	inner := w - 4
	var body []string
	var layers []*lipgloss.Layer
	maxLines := h - 6
	for i, l := range ls {
		if i >= maxLines {
			break
		}
		text := l.text
		if lipgloss.Width(text) > inner {
			text = truncate(text, inner)
		}
		pad := text + strings.Repeat(" ", max(0, inner-lipgloss.Width(text)))
		body = append(body, pad)
		if l.id != "" {
			s := pad
			if m.hover == l.id {
				s = m.st.hoverRow.Render(pad)
			}
			layers = append(layers, lipgloss.NewLayer(s).ID(l.id).X(x+2).Y(y+3+i).Z(11))
		}
	}
	bx := x + 2
	var row []string
	for _, b := range m.ov.buttons() {
		label := " " + b.label + " "
		s := m.button(b.id, label)
		layers = append(layers, lipgloss.NewLayer(s).ID(b.id).X(bx).Y(y+h-2).Z(11))
		row = append(row, s)
		bx += lipgloss.Width(label) + 2
	}
	content := m.st.title.Render(m.ov.title()) + "\n\n" + strings.Join(body, "\n") + "\n\n" + strings.Join(row, "  ")
	box := m.st.overlay.Width(w).Height(h).Render(content)
	return append([]*lipgloss.Layer{lipgloss.NewLayer(box).ID("overlay").X(x).Y(y).Z(10)}, layers...)
}

// ---- Help ----

type helpOverlay struct{}

func (helpOverlay) title() string { return "Help" }
func (helpOverlay) lines(m Model, _ int) []line {
	ls := []line{
		{text: "You can click everything: contacts, the message box, Send, the menu at the top and the buttons in dialogs. The wheel scrolls. Clicking outside a dialog closes it."},
		{text: ""},
		{text: "F1 Help · F2 Invite · F3 Add contact · F4 Settings · F5 All actions · F10 Quit"},
		{text: ""},
		{text: "Keys (" + cmpOr(m.km.Preset, "default") + " keymap; change it in Settings):"},
	}
	for _, l := range m.km.helpLines() {
		ls = append(ls, line{text: "  " + l})
	}
	return append(ls, line{text: "  alt+enter          new line in a message"}, line{text: ""},
		line{text: "To copy text with the mouse, hold Shift while you drag."})
}
func (helpOverlay) buttons() []btn                          { return []btn{{"ov:close", "Close"}} }
func (helpOverlay) key(m *Model, k tea.KeyPressMsg) tea.Cmd { return closeOnEnterOrEsc(m, k) }
func (helpOverlay) click(m *Model, id string) tea.Cmd {
	if id == "ov:close" {
		m.ov = nil
	}
	return nil
}
func (helpOverlay) msg(*Model, tea.Msg) tea.Cmd { return nil }

func closeOnEnterOrEsc(m *Model, k tea.KeyPressMsg) tea.Cmd {
	if s := k.String(); s == "esc" || s == "enter" || s == "f1" {
		m.ov = nil
	}
	return nil
}

// ---- Settings ----

type settingsOverlay struct {
	orig    Theme // restored on Cancel
	origClk bool
	origNot string
	origTxt bool
	origKm  Keymap
	origSb  string
	cursor  int // index into ThemeNames
	off     int // first visible theme row
}

const themeRows = 8

func newSettings(m *Model) *settingsOverlay {
	names := ThemeNames()
	cur := max(0, slices.Index(names, m.theme.Name))
	return &settingsOverlay{orig: m.theme, origClk: m.clock12, origNot: m.notifyMode, origTxt: m.notifyText, origKm: m.km, origSb: m.sidebar, cursor: cur, off: max(0, min(cur-themeRows/2, len(names)-themeRows))}
}

func (*settingsOverlay) title() string { return "Settings" }

func (s *settingsOverlay) lines(m Model, _ int) []line {
	names := ThemeNames()
	ls := []line{{text: "Colour theme (click one to try it; the wheel scrolls):"}}
	if s.off > 0 {
		ls = append(ls, line{text: "   ↑ more", id: "set:up"})
	} else {
		ls = append(ls, line{text: ""})
	}
	for i := s.off; i < min(len(names), s.off+themeRows); i++ {
		mark := "( )"
		if names[i] == m.theme.Name {
			mark = "(•)"
		}
		ls = append(ls, line{text: fmt.Sprintf(" %s %s", mark, names[i]), id: "theme:" + names[i]})
	}
	if s.off+themeRows < len(names) {
		ls = append(ls, line{text: "   ↓ more", id: "set:down"})
	} else {
		ls = append(ls, line{text: ""})
	}
	clk := "24-hour (15:04)"
	if m.clock12 {
		clk = "12-hour (3:04 PM)"
	}
	notify := map[string]string{"off": "off", "app": "in this window", "desktop": "in this window and on the desktop"}[m.notifyMode]
	text := "no (just \"New message from …\")"
	if m.notifyText {
		text = "yes"
	}
	ls = append(ls, line{text: ""}, line{text: " Clock: " + clk + "   (click to change)", id: "set:clock"},
		line{text: " New messages: " + notify, id: "set:notify"},
		line{text: " Message text in desktop notifications: " + text, id: "set:notifytext"},
		line{text: " Keys: " + cmpOr(m.km.Preset, "default") + " (default, vim, emacs)", id: "set:keymap"},
		line{text: " Contact list: " + m.sidebar + " (normal, narrow, hidden)", id: "set:sidebar"})
	return ls
}

func (*settingsOverlay) buttons() []btn {
	return []btn{{"ov:save", "Save"}, {"ov:cancel", "Cancel"}}
}

func (s *settingsOverlay) pick(m *Model, i int) {
	names := ThemeNames()
	s.cursor = (i + len(names)) % len(names)
	if s.cursor < s.off {
		s.off = s.cursor
	}
	if s.cursor >= s.off+themeRows {
		s.off = s.cursor - themeRows + 1
	}
	th, _, _ := LookupTheme(names[s.cursor], "")
	m.setTheme(th)
}

func (s *settingsOverlay) scroll(d int) {
	s.off = max(0, min(len(ThemeNames())-themeRows, s.off+d))
}

func (s *settingsOverlay) key(m *Model, k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "up", "k":
		s.pick(m, s.cursor-1)
	case "down", "j":
		s.pick(m, s.cursor+1)
	case "c":
		m.clock12 = !m.clock12
		m.refresh(false)
	case "enter":
		return s.click(m, "ov:save")
	case "esc", "f4":
		return s.click(m, "ov:cancel")
	}
	return nil
}

func (s *settingsOverlay) click(m *Model, id string) tea.Cmd {
	switch {
	case strings.HasPrefix(id, "theme:"):
		s.pick(m, slices.Index(ThemeNames(), strings.TrimPrefix(id, "theme:")))
	case id == "set:up":
		s.scroll(-1)
	case id == "set:down":
		s.scroll(1)
	case id == "set:clock":
		m.clock12 = !m.clock12
		m.refresh(false)
	case id == "set:notify":
		m.notifyMode = map[string]string{"off": "app", "app": "desktop", "desktop": "off"}[m.notifyMode]
	case id == "set:notifytext":
		m.notifyText = !m.notifyText
	case id == "set:keymap":
		names := KeymapNames()
		next := names[(slices.Index(names, cmpOr(m.km.Preset, "default"))+1)%len(names)]
		km, err := NewKeymap(next, m.keyOverrides)
		if err != nil {
			return m.notify(lvlErr, err.Error())
		}
		m.km = km
	case id == "set:sidebar":
		m.cycleSidebar()
	case id == "ov:save":
		m.ov = nil
		return m.saveSettings()
	case id == "ov:cancel":
		m.setTheme(s.orig)
		m.clock12, m.notifyMode, m.notifyText, m.km = s.origClk, s.origNot, s.origTxt, s.origKm
		if m.sidebar != s.origSb {
			m.sidebar = s.origSb
			m.layout()
		}
		m.refresh(false)
		m.ov = nil
	}
	return nil
}

func (s *settingsOverlay) msg(_ *Model, msg tea.Msg) tea.Cmd {
	if w, ok := msg.(tea.MouseWheelMsg); ok {
		if w.Mouse().Button == tea.MouseWheelUp {
			s.scroll(-1)
		} else if w.Mouse().Button == tea.MouseWheelDown {
			s.scroll(1)
		}
	}
	return nil
}

// ---- Invite ----

type inviteOverlay struct {
	uri, err string
}

type inviteMsg struct {
	uri string
	err error
}

func createInvite(a API) tea.Cmd {
	return func() tea.Msg {
		var r struct {
			URI string `json:"uri"`
		}
		err := a.Call("invite.create", map[string]any{"ttl_s": 86400}, &r)
		return inviteMsg{r.URI, err}
	}
}

func (*inviteOverlay) title() string { return "Invite a friend" }

func (o *inviteOverlay) lines(_ Model, width int) []line {
	ls := []line{{text: "Send this link to one friend, in person or over a chat you trust."}, {text: "It works once and expires in 24 hours."}, {text: ""}}
	switch {
	case o.err != "":
		ls = append(ls, line{text: o.err})
	case o.uri == "":
		ls = append(ls, line{text: "creating a link…"})
	default:
		for u := o.uri; u != ""; {
			n := min(len(u), width)
			ls = append(ls, line{text: u[:n]})
			u = u[n:]
		}
	}
	return append(ls, line{text: ""}, line{text: "Copy puts it on your clipboard (or hold Shift and drag to select)."})
}

func (*inviteOverlay) buttons() []btn {
	return []btn{{"ov:copy", "Copy link"}, {"ov:qr", "Show QR code"}, {"ov:new", "New link"}, {"ov:close", "Close"}}
}

func (o *inviteOverlay) key(m *Model, k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "c", "y":
		return o.click(m, "ov:copy")
	case "esc", "enter", "f2":
		m.ov = nil
	}
	return nil
}

func (o *inviteOverlay) click(m *Model, id string) tea.Cmd {
	switch id {
	case "ov:copy":
		if o.uri != "" {
			return tea.Batch(tea.SetClipboard(o.uri), m.notify(lvlOK, "Invite link copied"))
		}
	case "ov:qr":
		return openQR(m)
	case "ov:new":
		o.uri, o.err = "", ""
		return createInvite(m.api)
	case "ov:close":
		m.ov = nil
	}
	return nil
}

func (o *inviteOverlay) msg(m *Model, msg tea.Msg) tea.Cmd {
	if r, ok := msg.(inviteMsg); ok {
		if r.err != nil {
			o.err = friendly(r.err)
		} else {
			o.uri = r.uri
		}
	}
	return nil
}

// ---- Add contact ----

type addOverlay struct {
	link, name textinput.Model
	err        string
	busy       bool
}

type addedMsg struct {
	name string
	err  error
}

func newAdd() *addOverlay {
	link, name := textinput.New(), textinput.New()
	link.Placeholder = "beluga://invite/…"
	name.Placeholder = "optional: the name you want to see"
	link.CharLimit, name.CharLimit = 4096, 64
	link.Focus()
	return &addOverlay{link: link, name: name}
}

func (*addOverlay) title() string { return "Add a contact" }

func (o *addOverlay) lines(_ Model, width int) []line {
	o.link.SetWidth(width - 2)
	o.name.SetWidth(width - 2)
	ls := []line{
		{text: "Paste the invite link your friend sent you (ctrl+v, or right-click)."}, {text: ""},
		{text: "Link:"}, {text: o.link.View(), id: "field:link"}, {text: ""},
		{text: "Name:"}, {text: o.name.View(), id: "field:name"},
	}
	switch {
	case o.busy:
		ls = append(ls, line{text: ""}, line{text: "contacting your friend's device…"})
	case o.err != "":
		ls = append(ls, line{text: ""}, line{text: o.err})
	}
	return ls
}

func (*addOverlay) buttons() []btn { return []btn{{"ov:add", "Add"}, {"ov:cancel", "Cancel"}} }

func (o *addOverlay) key(m *Model, k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "esc", "f3":
		m.ov = nil
		return nil
	case "enter":
		return o.click(m, "ov:add")
	case "tab", "shift+tab":
		if o.link.Focused() {
			o.link.Blur()
			return o.name.Focus()
		}
		o.name.Blur()
		return o.link.Focus()
	}
	var cmd tea.Cmd
	if o.link.Focused() {
		o.link, cmd = o.link.Update(k)
	} else {
		o.name, cmd = o.name.Update(k)
	}
	return cmd
}

func (o *addOverlay) click(m *Model, id string) tea.Cmd {
	switch id {
	case "field:link":
		o.name.Blur()
		return o.link.Focus()
	case "field:name":
		o.link.Blur()
		return o.name.Focus()
	case "ov:add":
		uri := strings.TrimSpace(o.link.Value())
		if uri == "" || o.busy {
			o.err = "paste the link first"
			return nil
		}
		o.busy, o.err = true, ""
		name := strings.TrimSpace(o.name.Value())
		a := m.api
		return func() tea.Msg {
			var c Contact
			err := longCall(a, "contact.add", map[string]any{"uri": uri, "name": name}, &c)
			return addedMsg{c.Name, err}
		}
	case "ov:cancel":
		m.ov = nil
	}
	return nil
}

func (o *addOverlay) msg(m *Model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case addedMsg:
		o.busy = false
		if msg.err != nil {
			o.err = friendly(msg.err)
			return nil
		}
		m.ov = nil
		return tea.Batch(loadContacts(m.api), m.notify(lvlOK, fmt.Sprintf("Added %s. To be sure it's really them, click Verify.", clean(msg.name, false))))
	case tea.PasteMsg:
		var cmd tea.Cmd
		if o.link.Focused() {
			o.link, cmd = o.link.Update(msg)
		} else {
			o.name, cmd = o.name.Update(msg)
		}
		return cmd
	}
	return nil
}

// wrapLines word-wraps plain text lines to the dialog width; clickable lines stay single (they are rows).
func wrapLines(ls []line, width int) []line {
	var out []line
	for _, l := range ls {
		if l.id != "" || lipgloss.Width(l.text) <= width {
			out = append(out, l)
			continue
		}
		for _, part := range strings.Split(lipgloss.NewStyle().Width(width).Render(l.text), "\n") {
			out = append(out, line{text: strings.TrimRight(part, " ")})
		}
	}
	return out
}
