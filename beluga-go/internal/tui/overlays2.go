package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/marinohq/beluga/beluga-go/internal/discovery/invite"
)

// wider is implemented by dialogs that want more than overlayWidth columns.
type wider interface{ width(m Model) int }

// ---- QR code (full screen) ----

type qrOverlay struct {
	uri, err string
	hints    int // addresses in the current invite; fewer are tried while the code doesn't fit
}

// qrInviteMsg carries a compact invite (the three best addresses) made for the QR code.
type qrInviteMsg struct {
	uri string
	err error
}

// openQR creates a compact invite for the QR view: every address repeats the 52-character peer ID, so a full
// invite makes a code too big for most windows.
func openQR(m *Model) tea.Cmd {
	o := &qrOverlay{hints: 3}
	m.ov = o
	return o.request(m.api)
}

func (o *qrOverlay) request(a API) tea.Cmd {
	n := o.hints
	return func() tea.Msg {
		var r struct {
			URI string `json:"uri"`
		}
		err := a.Call("invite.create", map[string]any{"ttl_s": 86400, "max_hints": n}, &r)
		return qrInviteMsg{r.URI, err}
	}
}

func (*qrOverlay) title() string     { return "Scan to add me" }
func (*qrOverlay) width(m Model) int { return m.width - 2 }
func (*qrOverlay) buttons() []btn    { return []btn{{"ov:copy", "Copy link"}, {"ov:close", "Close"}} }
func (o *qrOverlay) msg(m *Model, msg tea.Msg) tea.Cmd {
	r, ok := msg.(qrInviteMsg)
	if !ok {
		return nil
	}
	if r.err != nil {
		o.err = friendly(r.err)
		return nil
	}
	// A node older than this app ignores max_hints and returns every address: say so instead of drawing a QR code
	// nobody's window can hold.
	if inv, err := invite.Parse(r.uri); err == nil && len(inv.Hints) > o.hints {
		o.err = "Your belugad is older than this app: it ignored the request for a short invite. Restart belugad " +
			"(stop it, then start it again) and open this again. Copy link still works meanwhile."
		o.uri = r.uri
		return nil
	}
	// Fewer addresses make a smaller code: step down until it fits the window (one good address is usually enough
	// in person). Unused invites expire on their own.
	if art, _, _, _ := qrRender(r.uri, m.width-6, m.height-9); art == "" && o.hints > 1 {
		o.hints--
		return o.request(m.api)
	}
	o.uri = r.uri
	return nil
}

func (o *qrOverlay) lines(m Model, width int) []line {
	switch {
	case o.err != "":
		return []line{{text: o.err}}
	case o.uri == "":
		return []line{{text: "creating an invite…"}}
	}
	code, needW, needH, quarter := qrRender(o.uri, width, m.height-9)
	if code == "" {
		return []line{{text: fmt.Sprintf("The window is too small for the QR code: it needs %d columns and %d rows (now %d × %d).", needW+6, needH+9, m.width, m.height)},
			{text: "Make the window bigger or the font smaller (ctrl and minus), or use Copy link."}}
	}
	var ls []line
	for _, row := range strings.Split(code, "\n") {
		ls = append(ls, line{text: row})
	}
	note := "Your friend scans this, or you send them the link. It works once, for 24 hours."
	if quarter {
		note = "Drawn small to fit the window; if a phone won't read it, make the window bigger. It works once, for 24 hours."
	}
	return append(ls, line{text: note})
}

func (o *qrOverlay) key(m *Model, k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "c", "y":
		return o.click(m, "ov:copy")
	case "esc", "enter", "q":
		m.ov = nil
	}
	return nil
}

func (o *qrOverlay) click(m *Model, id string) tea.Cmd {
	switch id {
	case "ov:copy":
		m.ov = nil
		return tea.Batch(tea.SetClipboard(o.uri), m.notify(lvlOK, "Invite link copied"))
	case "ov:close":
		m.ov = nil
	}
	return nil
}

// ---- Verify a contact ----

type verifyOverlay struct {
	c      Contact
	number string
	err    string
}

type safetyMsg struct {
	number string
	err    error
}

type verifiedMsg struct {
	name     string
	verified bool
	err      error
}

func loadSafety(a API, short string) tea.Cmd {
	return func() tea.Msg {
		var r struct {
			Number string `json:"safety_number"`
		}
		err := a.Call("contact.safety", map[string]any{"contact": short}, &r)
		return safetyMsg{r.Number, err}
	}
}

func (o *verifyOverlay) title() string { return "Verify " + clean(o.c.Name, false) }

func (o *verifyOverlay) lines(_ Model, _ int) []line {
	name := clean(o.c.Name, false)
	ls := []line{{text: "Compare this number with " + name + ", in person or on a call. You both see the same 60 digits if nobody is in between."}, {text: ""}}
	switch {
	case o.err != "":
		ls = append(ls, line{text: o.err})
	case o.number == "":
		ls = append(ls, line{text: "  …"})
	default:
		g := strings.Fields(o.number)
		ls = append(ls, line{text: "    " + strings.Join(g[:min(6, len(g))], "  ")})
		if len(g) > 6 {
			ls = append(ls, line{text: "    " + strings.Join(g[6:], "  ")})
		}
	}
	ls = append(ls, line{text: ""})
	if o.c.Verified {
		ls = append(ls, line{text: "You already verified " + name + "."})
	} else {
		ls = append(ls, line{text: "If any digit differs, someone else may have used your invite: remove this contact and swap a new invite in person."})
	}
	return ls
}

func (o *verifyOverlay) buttons() []btn {
	if o.c.Verified {
		return []btn{{"ov:close", "Close"}, {"ov:unverify", "Mark as not verified"}}
	}
	return []btn{{"ov:match", "The numbers match"}, {"ov:close", "Not now"}}
}

func (o *verifyOverlay) key(m *Model, k tea.KeyPressMsg) tea.Cmd {
	if s := k.String(); s == "esc" || s == "enter" {
		m.ov = nil
	}
	return nil
}

func setVerified(a API, short string, v bool) tea.Cmd {
	return func() tea.Msg {
		var c Contact
		err := a.Call("contact.verify", map[string]any{"contact": short, "verified": v}, &c)
		return verifiedMsg{c.Name, v, err}
	}
}

func (o *verifyOverlay) click(m *Model, id string) tea.Cmd {
	switch id {
	case "ov:match":
		m.ov = nil
		return setVerified(m.api, o.c.Short, true)
	case "ov:unverify":
		m.ov = nil
		return setVerified(m.api, o.c.Short, false)
	case "ov:close":
		m.ov = nil
	}
	return nil
}

func (o *verifyOverlay) msg(_ *Model, msg tea.Msg) tea.Cmd {
	if r, ok := msg.(safetyMsg); ok {
		if r.err != nil {
			o.err = friendly(r.err)
		} else {
			o.number = r.number
		}
	}
	return nil
}

// ---- Remove a contact ----

type removeOverlay struct{ c Contact }

type removedMsg struct {
	name string
	err  error
}

func (o *removeOverlay) title() string { return "Remove " + clean(o.c.Name, false) + "?" }
func (o *removeOverlay) lines(Model, int) []line {
	return []line{{text: "This deletes " + clean(o.c.Name, false) + " and your whole conversation from this device."},
		{text: "They can only come back with a new invite. This can't be undone."}}
}
func (*removeOverlay) buttons() []btn { return []btn{{"ov:cancel", "Keep"}, {"ov:remove", "Remove"}} }
func (o *removeOverlay) key(m *Model, k tea.KeyPressMsg) tea.Cmd {
	if s := k.String(); s == "esc" || s == "n" {
		m.ov = nil
	}
	return nil
}
func (o *removeOverlay) click(m *Model, id string) tea.Cmd {
	switch id {
	case "ov:remove":
		m.ov = nil
		a, short := m.api, o.c.Short
		return func() tea.Msg {
			var r struct {
				Name string `json:"name"`
			}
			err := a.Call("contact.remove", map[string]any{"contact": short}, &r)
			return removedMsg{r.Name, err}
		}
	case "ov:cancel":
		m.ov = nil
	}
	return nil
}
func (*removeOverlay) msg(*Model, tea.Msg) tea.Cmd { return nil }

// ---- Send a file ----

type sendFileOverlay struct {
	c    Contact
	path textinput.Model
	err  string
}

type fileSentMsg struct {
	name, contact string
	err           error
	waiting       bool // the contact was offline: the file goes when they're back
}

func newSendFile(c Contact) *sendFileOverlay {
	p := textinput.New()
	p.Placeholder = "~/Pictures/photo.jpg"
	p.CharLimit = 4096
	p.Focus()
	return &sendFileOverlay{c: c, path: p}
}

func (o *sendFileOverlay) title() string { return "Send a file to " + clean(o.c.Name, false) }

func (o *sendFileOverlay) lines(_ Model, width int) []line {
	o.path.SetWidth(width - 2)
	ls := []line{{text: "Drag a file from your file manager into this window, or type its path."}, {text: ""},
		{text: "File:"}, {text: o.path.View(), id: "field:path"}, {text: ""},
		{text: "Files over 25 MiB wait until " + clean(o.c.Name, false) + " accepts them."}}
	if o.err != "" {
		ls = append(ls, line{text: ""}, line{text: o.err})
	}
	return ls
}

func (*sendFileOverlay) buttons() []btn { return []btn{{"ov:send", "Send"}, {"ov:cancel", "Cancel"}} }

// filePath turns typed or dropped text into a path: drag-and-drop pastes it quoted or with escaped spaces, and
// sometimes as a file:// URL.
func filePath(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "file://")
	if len(s) >= 2 && (s[0] == '\'' && s[len(s)-1] == '\'' || s[0] == '"' && s[len(s)-1] == '"') {
		s = s[1 : len(s)-1]
	}
	s = strings.ReplaceAll(s, `\ `, " ")
	if strings.HasPrefix(s, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			s = filepath.Join(home, s[2:])
		}
	}
	return s
}

func (o *sendFileOverlay) key(m *Model, k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "esc":
		m.ov = nil
		return nil
	case "enter":
		return o.click(m, "ov:send")
	}
	var cmd tea.Cmd
	o.path, cmd = o.path.Update(k)
	return cmd
}

func (o *sendFileOverlay) click(m *Model, id string) tea.Cmd {
	switch id {
	case "field:path":
		return o.path.Focus()
	case "ov:send":
		p := filePath(o.path.Value())
		fi, err := os.Stat(p)
		switch {
		case p == "":
			o.err = "choose a file first"
			return nil
		case err != nil:
			o.err = "can't find that file"
			return nil
		case fi.IsDir():
			o.err = "that is a folder; choose a file"
			return nil
		}
		abs, _ := filepath.Abs(p)
		m.ov = nil
		a, short, name := m.api, o.c.Short, filepath.Base(abs)
		return tea.Batch(m.notify(lvlInfo, "Sending "+name+"…"), func() tea.Msg {
			var r struct {
				Name  string `json:"name"`
				State string `json:"state"`
			}
			err := longCall(a, "file.send", map[string]any{"contact": short, "path": abs, "clean": true}, &r)
			return fileSentMsg{name, short, err, r.State == "waiting"}
		})
	case "ov:cancel":
		m.ov = nil
	}
	return nil
}

func (o *sendFileOverlay) msg(_ *Model, msg tea.Msg) tea.Cmd {
	if p, ok := msg.(tea.PasteMsg); ok {
		o.path.SetValue(filePath(p.Content))
		o.path.CursorEnd()
	}
	return nil
}

// ---- Incoming file offer ----

type offer struct {
	transfer, contact, from, name string
	size                          int64
}

type fileOfferOverlay struct{ o offer }

type acceptedMsg struct {
	accept bool
	name   string
	err    error
}

func (f *fileOfferOverlay) title() string { return "A file from " + clean(f.o.from, false) }
func (f *fileOfferOverlay) lines(Model, int) []line {
	return []line{{text: clean(f.o.from, false) + " wants to send you:"}, {text: ""},
		{text: "    " + clean(f.o.name, false) + "  (" + humanSize(f.o.size) + ")"}, {text: ""},
		{text: "Accept only files you expect. If you don't answer within 10 minutes, it is declined."}}
}
func (*fileOfferOverlay) buttons() []btn {
	return []btn{{"ov:accept", "Accept"}, {"ov:decline", "Decline"}}
}
func (f *fileOfferOverlay) key(m *Model, k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "y":
		return f.click(m, "ov:accept")
	case "n", "esc":
		return f.click(m, "ov:decline")
	}
	return nil
}
func (f *fileOfferOverlay) click(m *Model, id string) tea.Cmd {
	if id != "ov:accept" && id != "ov:decline" {
		return nil
	}
	accept := id == "ov:accept"
	m.ov = nil
	if accept {
		m.transfers[f.o.transfer] = transfer{name: f.o.name, dir: "in", total: f.o.size}
	}
	a, tid, name := m.api, f.o.transfer, f.o.name
	cmds := []tea.Cmd{func() tea.Msg {
		err := a.Call("file.accept", map[string]any{"transfer": tid, "accept": accept}, nil)
		return acceptedMsg{accept, name, err}
	}}
	if next := m.nextOffer(); next != nil {
		cmds = append(cmds, next)
	}
	return tea.Batch(cmds...)
}
func (*fileOfferOverlay) msg(*Model, tea.Msg) tea.Cmd { return nil }

// nextOffer opens the next waiting file offer, if no dialog is open.
func (m *Model) nextOffer() tea.Cmd {
	if m.ov != nil || len(m.offers) == 0 {
		return nil
	}
	m.ov = &fileOfferOverlay{o: m.offers[0]}
	m.offers = m.offers[1:]
	return nil
}

func humanSize(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KiB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d bytes", n)
}

// ---- All actions (palette) ----

type action struct {
	label string
	run   func(m *Model) tea.Cmd
}

type paletteOverlay struct {
	filter textinput.Model
	cursor int
	all    []action
}

func newPalette(m *Model) *paletteOverlay {
	f := textinput.New()
	f.Placeholder = "type to search…"
	f.Focus()
	open := func(id string) func(m *Model) tea.Cmd {
		return func(m *Model) tea.Cmd { m.ov = nil; next, cmd := m.click(id); *m = next.(Model); return cmd }
	}
	acts := []action{
		{"Invite a friend", open("menu:invite")}, {"Show my invite as a QR code", openQR},
		{"Add a contact from a link", open("menu:add")}, {"Settings", open("menu:settings")}, {"Help", open("menu:help")},
	}
	if c, ok := m.selected(); ok {
		n := clean(c.Name, false)
		acts = append(acts, action{"Send a file to " + n, open("chat:file")}, action{"Verify " + n, open("chat:verify")},
			action{"Remove " + n, open("chat:remove")})
	}
	for i, c := range m.contacts {
		acts = append(acts, action{"Open chat with " + clean(c.Name, false), open(fmt.Sprintf("contact:%d", i))})
	}
	acts = append(acts, action{"Quit", func(*Model) tea.Cmd { return tea.Quit }})
	return &paletteOverlay{filter: f, all: acts}
}

func (p *paletteOverlay) shown() []action {
	q := strings.ToLower(strings.TrimSpace(p.filter.Value()))
	var out []action
	for _, a := range p.all {
		if q == "" || strings.Contains(strings.ToLower(a.label), q) {
			out = append(out, a)
		}
	}
	return out
}

func (*paletteOverlay) title() string { return "All actions" }

func (p *paletteOverlay) lines(_ Model, width int) []line {
	p.filter.SetWidth(width - 2)
	ls := []line{{text: p.filter.View()}, {text: ""}}
	acts := p.shown()
	for i, a := range acts {
		if i >= 12 {
			ls = append(ls, line{text: fmt.Sprintf("   … %d more: type to narrow down", len(acts)-12)})
			break
		}
		mark := "  "
		if i == p.cursor {
			mark = "▸ "
		}
		ls = append(ls, line{text: mark + a.label, id: fmt.Sprintf("pal:%d", i)})
	}
	if len(acts) == 0 {
		ls = append(ls, line{text: "  nothing matches"})
	}
	return ls
}

func (*paletteOverlay) buttons() []btn { return []btn{{"ov:close", "Close"}} }

func (p *paletteOverlay) key(m *Model, k tea.KeyPressMsg) tea.Cmd {
	acts := p.shown()
	switch k.String() {
	case "esc", "ctrl+p", "f5":
		m.ov = nil
		return nil
	case "up":
		p.cursor = max(0, p.cursor-1)
		return nil
	case "down":
		p.cursor = min(max(0, len(acts)-1), p.cursor+1)
		return nil
	case "enter":
		if p.cursor < len(acts) {
			return acts[p.cursor].run(m)
		}
		return nil
	}
	var cmd tea.Cmd
	p.filter, cmd = p.filter.Update(k)
	p.cursor = 0
	return cmd
}

func (p *paletteOverlay) click(m *Model, id string) tea.Cmd {
	if id == "ov:close" {
		m.ov = nil
		return nil
	}
	var i int
	if _, err := fmt.Sscanf(id, "pal:%d", &i); err == nil {
		if acts := p.shown(); i < len(acts) {
			return acts[i].run(m)
		}
	}
	return nil
}

func (*paletteOverlay) msg(*Model, tea.Msg) tea.Cmd { return nil }

// progressBar draws a text progress bar with the percentage in words, so it reads without colour.
func progressBar(done, total int64, width int) string {
	if total <= 0 {
		return ""
	}
	pct := float64(done) / float64(total)
	filled := int(pct * float64(width))
	return strings.Repeat("█", filled) + strings.Repeat("░", max(0, width-filled)) + fmt.Sprintf(" %3.0f%%", pct*100)
}
