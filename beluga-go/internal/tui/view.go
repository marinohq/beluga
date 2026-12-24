package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// The screen is a scene of layers. Everything clickable is a layer with an ID ("menu:help", "contact:3", "send",
// "ov:save", …), and a mouse event is resolved by hit-testing the same scene, so what you click is always what is
// drawn there.
//
//	row 0            menu bar   (F1 Help · F2 Invite · F3 Add contact · F4 Settings · F10 Quit)
//	rows 1 … h-2     contacts panel | conversation + composer with a Send button
//	row h-1          status line
const (
	composerLines = 3
	minWidth      = 60
	minHeight     = 14
	sendLabel     = " Send ⏎ "
)

type menuItem struct{ id, key, label string }

var menu = []menuItem{
	{"help", "F1", "Help"}, {"invite", "F2", "Invite"}, {"add", "F3", "Add contact"},
	{"settings", "F4", "Settings"}, {"actions", "F5", "All actions"}, {"quit", "F10", "Quit"},
}

func (m Model) sidebarWidth() int {
	switch m.sidebar {
	case "hidden":
		return 0
	case "narrow":
		return min(18, max(14, m.width/6))
	}
	return min(30, max(18, m.width/4))
}
func (m Model) panelsHeight() int { return m.height - 2 }
func (m Model) chatHeight() int   { return m.panelsHeight() - (composerLines + 2) }
func (m Model) sendWidth() int    { return lipgloss.Width(sendLabel) + 2 }

// contactRows is how many contact rows fit in the panel (border, title and border take three lines).
func (m Model) contactRows() int { return max(1, m.panelsHeight()-3) }

// layout sizes the viewport and composer for the window.
func (m *Model) layout() {
	mainW := m.width - m.sidebarWidth()
	m.vp.SetWidth(max(10, mainW-2))
	m.vp.SetHeight(max(1, m.chatHeight()-3))
	m.ta.SetWidth(max(10, mainW-2-m.sendWidth()))
	m.ta.SetHeight(composerLines)
}

func (m Model) clock(t time.Time) string {
	if m.clock12 {
		return t.Format("3:04 PM")
	}
	return t.Format("15:04")
}

// refresh redraws the conversation into the viewport; bottom scrolls to the newest message.
func (m *Model) refresh(bottom bool) {
	c, ok := m.selected()
	if !ok {
		m.vp.SetContent(m.st.faint.Render("No contacts yet.\n\nClick \"Invite\" (or press F2) to create a link for a friend,\n" +
			"or \"Add contact\" (F3) to paste the link a friend sent you."))
		return
	}
	w := max(10, m.vp.Width())
	var b strings.Builder
	var lastDay string
	for _, msg := range m.hist[c.Short] {
		t := time.UnixMilli(msg.SentAtMS)
		if day := t.Format("Mon 2 Jan 2006"); day != lastDay {
			if lastDay != "" {
				b.WriteString("\n")
			}
			b.WriteString(m.st.faint.Render("── " + day + " ──"))
			b.WriteString("\n")
			lastDay = day
		}
		who := m.st.them.Render(clean(c.Name, false))
		if msg.Outgoing {
			who = m.st.me.Render("me")
		}
		state := ""
		if note := msg.StateNote(); note != "" {
			state = m.st.faint.Render(" " + note)
		}
		line := fmt.Sprintf("%s %s: %s%s", m.st.faint.Render(m.clock(t)), who, m.st.text.Render(clean(msg.Body(), true)), state)
		b.WriteString(lipgloss.NewStyle().Width(w).Render(line))
		b.WriteString("\n")
	}
	if len(m.hist[c.Short]) == 0 && m.loaded[c.Short] {
		b.WriteString(m.st.faint.Render("No messages yet. Say hello."))
	}
	m.vp.SetContent(b.String())
	if bottom {
		m.vp.GotoBottom()
	}
}

func (m Model) button(id, label string) string {
	if m.hover == id {
		return m.st.btnHover.Render(label)
	}
	return m.st.btn.Render(label)
}

func (m Model) menuBar() (string, []*lipgloss.Layer) {
	var layers []*lipgloss.Layer
	x := 0
	brand := m.st.menuBrand.Render(" Beluga ")
	x += lipgloss.Width(brand) + 1
	for _, it := range menu {
		id := "menu:" + it.id
		label := " " + it.key + " " + it.label + " "
		s := m.st.menuItem.Render(label)
		if m.hover == id {
			s = m.st.btnHover.Render(label)
		}
		layers = append(layers, lipgloss.NewLayer(s).ID(id).X(x).Y(0).Z(1))
		x += lipgloss.Width(label) + 1
	}
	right := ""
	if m.self != "" {
		right = " you: " + m.self + " "
	}
	bar := brand + strings.Repeat(" ", max(0, m.width-lipgloss.Width(brand)-lipgloss.Width(right))) + right
	return m.st.menuBar.Width(m.width).Render(bar), layers
}

func (m Model) contactRow(i int, c Contact) string {
	inner := m.sidebarWidth() - 2
	dot := "○ "
	if c.Online {
		dot = "● "
	}
	name := dot + clean(c.Name, false)
	mark := ""
	if c.Verified {
		mark = " ✓"
	}
	badge := ""
	if n := m.unread[c.Short]; n > 0 {
		badge = fmt.Sprintf(" %d new", n)
	}
	room := inner - 2 - lipgloss.Width(mark) - lipgloss.Width(badge)
	if lipgloss.Width(name) > room {
		name = truncate(name, room)
	}
	row := " " + name + mark + strings.Repeat(" ", max(0, room-lipgloss.Width(name))) + badge + " "
	switch {
	case i == m.sel && m.focus == focusContacts:
		return m.st.selRow.Render(row)
	case i == m.sel:
		return m.st.selRowDim.Render(row)
	case m.hover == fmt.Sprintf("contact:%d", i):
		return m.st.hoverRow.Render(row)
	}
	return m.st.text.Render(row)
}

func (m Model) contactsPanel() (string, []*lipgloss.Layer) {
	w, h := m.sidebarWidth(), m.panelsHeight()
	style, head := m.st.border, " Contacts"
	if m.focus == focusContacts {
		style, head = m.st.focused, " Contacts ◂"
	}
	var rows []string
	var layers []*lipgloss.Layer
	end := min(len(m.contacts), m.coff+m.contactRows())
	for i := m.coff; i < end; i++ {
		row := m.contactRow(i, m.contacts[i])
		rows = append(rows, row)
		layers = append(layers, lipgloss.NewLayer(row).ID(fmt.Sprintf("contact:%d", i)).X(1).Y(3+i-m.coff).Z(1))
	}
	if len(rows) == 0 {
		rows = append(rows, m.st.faint.Render(" (none yet)"))
	}
	box := style.Width(w).Height(h).Render(m.st.title.Render(head) + "\n" + strings.Join(rows, "\n"))
	return box, layers
}

func (m Model) chatPanel() (string, []*lipgloss.Layer) {
	w, x := m.width-m.sidebarWidth(), m.sidebarWidth()
	head := " "
	if c, ok := m.selected(); ok {
		head += clean(c.Name, false)
		if c.Verified {
			head += " ✓ verified"
		}
		if c.Online {
			head += " · online" + routeWords(c.Route)
		} else {
			head += " · offline (messages wait)"
		}
	}
	chatH := m.chatHeight()
	chat := m.st.border.Width(w).Height(chatH).Render(m.st.title.Render(head) + "\n" + m.vp.View())
	var headButtons []*lipgloss.Layer
	if _, ok := m.selected(); ok {
		bx := m.width - 2
		for _, b := range []btn{{"chat:remove", "Remove"}, {"chat:verify", "Verify"}, {"chat:file", "Send file"}} {
			s := m.button(b.id, " "+b.label+" ")
			bx -= lipgloss.Width(s) + 1
			headButtons = append(headButtons, lipgloss.NewLayer(s).ID(b.id).X(bx).Y(2).Z(2))
		}
	}
	style := m.st.border
	if m.focus == focusComposer {
		style = m.st.focused
	}
	compY := 1 + chatH
	comp := style.Width(w).Height(composerLines + 2).Render(m.ta.View())
	send := m.button("send", sendLabel)
	layers := []*lipgloss.Layer{
		lipgloss.NewLayer(comp).ID("composer").X(x).Y(compY).Z(1),
		lipgloss.NewLayer(send).ID("send").X(m.width - 1 - lipgloss.Width(send) - 1).Y(compY + 2).Z(2),
	}
	return chat, append(layers, headButtons...)
}

func (m Model) statusLine() string {
	hints := "click a contact or press ↑↓ · tab: write a message · F1 help"
	if m.focus == focusComposer {
		hints = "enter or Send: send · alt+enter: new line · esc: contacts · F1 help"
	}
	right := m.transfersLine()
	if !m.stream {
		right += "not connected to the node "
	}
	left := " " + hints
	if m.status != "" {
		left = " " + m.status
	}
	gap := m.width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		left = truncate(left, max(1, m.width-lipgloss.Width(right)-1))
		gap = 1
	}
	return m.st.status.Render(left + strings.Repeat(" ", gap) + right)
}

// scene builds every layer of the screen; View renders it and mouse handling hit-tests it.
func (m Model) scene() *lipgloss.Compositor {
	if m.width < minWidth || m.height < minHeight {
		msg := fmt.Sprintf("The window is too small (%d×%d).\nBeluga needs at least %d×%d.", m.width, m.height, minWidth, minHeight)
		return lipgloss.NewCompositor(lipgloss.NewLayer(msg))
	}
	bar, menuLayers := m.menuBar()
	contacts, rowLayers := m.contactsPanel()
	chat, chatLayers := m.chatPanel()
	layers := []*lipgloss.Layer{
		lipgloss.NewLayer(bar).X(0).Y(0),
		lipgloss.NewLayer(chat).ID("chat").X(m.sidebarWidth()).Y(1),
		lipgloss.NewLayer(m.statusLine()).X(0).Y(m.height - 1),
	}
	if m.sidebarWidth() > 0 {
		layers = append(layers, lipgloss.NewLayer(contacts).ID("contacts").X(0).Y(1))
		layers = append(layers, rowLayers...)
	}
	layers = append(layers, menuLayers...)
	layers = append(layers, chatLayers...)
	if m.ov != nil {
		layers = append(layers, m.overlayLayers()...)
	}
	layers = append(layers, m.toastLayers()...)
	return lipgloss.NewCompositor(layers...)
}

// View draws the whole screen.
func (m Model) View() tea.View {
	v := tea.NewView(m.scene().Render())
	v.AltScreen = true
	if m.mouse {
		v.MouseMode = tea.MouseModeAllMotion // motion too, for hover highlights
	}
	v.WindowTitle = "Beluga"
	v.ReportFocus = true // notifications go to the desktop only while the window is in the background
	v.BackgroundColor = m.st.bg
	return v
}

func truncate(s string, w int) string {
	if w <= 1 {
		return "…"
	}
	out := []rune{}
	for _, r := range s {
		if lipgloss.Width(string(append(out, r))) > w-1 {
			break
		}
		out = append(out, r)
	}
	return string(out) + "…"
}

// routeWords says how an online contact is reached, to follow "online"; "" for a route it doesn't know.
func routeWords(route string) string {
	switch route {
	case "direct":
		return ", directly"
	case "relay":
		return ", through a relay"
	case "tor":
		return ", through Tor"
	}
	return ""
}
