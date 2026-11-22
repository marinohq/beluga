package tui

import (
	"fmt"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// Toasts are short-lived messages in the bottom-right corner, above the status line (the pattern of lazygit's
// "copied" toast and Crush's status messages with a time-to-live). Each carries an icon and a word, never colour
// alone; it dismisses itself, or on a click; errors stay longer. The status line keeps lasting state only.

type level int

const (
	lvlInfo level = iota
	lvlOK
	lvlWarn
	lvlErr
)

var (
	levelIcon = [...]string{"i", "✓", "!", "✗"}
	levelTTL  = [...]time.Duration{5 * time.Second, 3 * time.Second, 6 * time.Second, 10 * time.Second}
)

const maxToasts = 3

type toast struct {
	id      int
	lvl     level
	text    string
	contact string // clicking opens this conversation ("" = just dismiss)
}

type toastExpiredMsg struct{ id int }

// notify adds a toast and schedules its expiry.
func (m *Model) notify(l level, text string) tea.Cmd {
	return m.notifyAbout(l, text, "")
}

func (m *Model) notifyAbout(l level, text, contact string) tea.Cmd {
	m.toastSeq++
	t := toast{id: m.toastSeq, lvl: l, text: text, contact: contact}
	m.toasts = append([]toast{t}, m.toasts...)
	if len(m.toasts) > maxToasts {
		m.toasts = m.toasts[:maxToasts]
	}
	id := t.id
	return toastTimer(levelTTL[l], func(time.Time) tea.Msg { return toastExpiredMsg{id} })
}

// toastTimer is tea.Tick; tests replace it so they don't sleep.
var toastTimer = tea.Tick

func (m *Model) dismiss(id int) {
	for i, t := range m.toasts {
		if t.id == id {
			m.toasts = append(m.toasts[:i:i], m.toasts[i+1:]...)
			return
		}
	}
}

const toastWidth = 44

// toastLayers stacks toasts in the top-right corner under the chat header, newest first: over the top of the
// conversation, never over the header buttons, the composer or the Send button.
func (m Model) toastLayers() []*lipgloss.Layer {
	var layers []*lipgloss.Layer
	y := 3 // below the menu bar and the chat header's buttons (Send file, Verify, Remove)
	for _, t := range m.toasts {
		style := m.st.toast[t.lvl]
		id := fmt.Sprintf("toast:%d", t.id)
		if m.hover == id {
			style = style.Underline(true)
		}
		icon := levelIcon[t.lvl]
		if t.contact != "" {
			icon = "✉"
		}
		w := min(toastWidth, m.width-4)
		body := lipgloss.NewStyle().Width(w - 4).Render(icon + " " + t.text)
		box := style.Width(w).Render(body)
		if y+lipgloss.Height(box) > m.height-composerLines-3 {
			break
		}
		z := 20
		if m.ov != nil {
			z = 5 // an open dialog stays on top: a toast must never cover its buttons
		}
		layers = append(layers, lipgloss.NewLayer(box).ID(id).X(m.width-w-1).Y(y).Z(z))
		y += lipgloss.Height(box)
	}
	return layers
}

// ---- desktop notifications ----

// desktopSeq picks the escape sequence the terminal understands for a desktop notification: OSC 99 (kitty),
// OSC 777 (Ghostty, foot, VTE terminals, WezTerm), OSC 9 (iTerm2), else the bell. Inside tmux the sequence is wrapped
// for passthrough (needs `set -g allow-passthrough on`). Title and body are cleaned: a contact's name must not be
// able to end the sequence early.
func desktopSeq(title, body string) string {
	strip := func(s string) string {
		s = clean(s, false)
		return strings.NewReplacer(";", ",", "\uFFFD", "").Replace(s)
	}
	title, body = strip(title), strip(body)
	var seq string
	switch {
	case os.Getenv("KITTY_WINDOW_ID") != "":
		seq = "\x1b]99;i=beluga:d=0;" + title + "\x1b\\\x1b]99;i=beluga:d=1:p=body;" + body + "\x1b\\"
	case os.Getenv("TERM_PROGRAM") == "iTerm.app":
		seq = "\x1b]9;" + title + ": " + body + "\x07"
	case os.Getenv("TERM_PROGRAM") == "ghostty", os.Getenv("TERM_PROGRAM") == "WezTerm", os.Getenv("VTE_VERSION") != "",
		strings.HasPrefix(os.Getenv("TERM"), "foot"):
		seq = "\x1b]777;notify;" + title + ";" + body + "\x07"
	default:
		return "\a"
	}
	if os.Getenv("TMUX") != "" {
		seq = "\x1bPtmux;" + strings.ReplaceAll(seq, "\x1b", "\x1b\x1b") + "\x1b\\"
	}
	return seq
}
