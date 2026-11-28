package tui

import (
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/BurntSushi/toml"

	"github.com/marinohq/beluga/beluga-go/internal/theme"
)

// Theme fills the roles the interface draws with. The code never names a colour; it names a role. Values are
// "#rrggbb" hex, or an ANSI index ("0"–"15") for the terminal theme. An empty Base means "keep the terminal's
// background".
type Theme struct {
	Name    string `toml:"name"`
	Inherit string `toml:"inherit"` // custom themes: start from this built-in, override what is set
	Dark    bool   `toml:"dark"`
	Base    string `toml:"base"`    // background
	Surface string `toml:"surface"` // status line, selected row
	Border  string `toml:"border"`
	Focus   string `toml:"focus"`  // border of the focused panel
	Text    string `toml:"text"`   // body text
	Muted   string `toml:"muted"`  // timestamps, hints, "(waiting)"
	Accent  string `toml:"accent"` // contact names, links
	Me      string `toml:"me"`     // your own name in a conversation
	Good    string `toml:"good"`   // verified ✓
	Warn    string `toml:"warn"`   // unread counts
	Bad     string `toml:"bad"`    // errors
}

// builtin is what the terminal app offers: the terminal's own colours, the shared themes (internal/theme, the same
// data as the desktop and Android apps), and "mono", no colours at all (what NO_COLOR selects). The Beluga themes keep
// their older names here, so existing tui.toml files still work.
var builtin = builtinThemes()

var oldNames = map[string]string{"beluga-dark": "balu", "beluga-light": "balu-light"}

func builtinThemes() []Theme {
	out := []Theme{{Name: "terminal", Border: "8", Focus: "4", Text: "", Muted: "8", Accent: "4", Me: "5", Good: "2", Warn: "3", Bad: "1"}}
	for _, s := range theme.Builtins() {
		t := fromShared(s)
		if old, ok := oldNames[s.ID]; ok {
			t.Name = old
		}
		out = append(out, t)
	}
	return append(out, Theme{Name: "mono"})
}

// fromShared maps the shared roles to the terminal's (the table in assets/brand/themes/README.md).
func fromShared(s theme.Theme) Theme {
	r := s.Roles
	return Theme{Name: s.ID, Dark: s.Dark, Base: r.Bg, Surface: r.InBubble, Border: r.Line, Focus: r.Focus, Text: r.Text,
		Muted: r.Muted, Accent: r.Accent, Me: r.Me, Good: r.Ok, Warn: r.Warn, Bad: r.Danger}
}

// findBuiltin finds a built-in theme by its name here or by its shared ID.
func findBuiltin(name string) (Theme, bool) {
	for _, t := range builtin {
		if t.Name == name || (name != "" && oldNames[name] == t.Name) {
			if name != t.Name {
				t.Name = name
			}
			return t, true
		}
	}
	return Theme{}, false
}

// ThemeNames lists the built-in themes in display order.
func ThemeNames() []string {
	out := make([]string, len(builtin))
	for i, t := range builtin {
		out[i] = t.Name
	}
	return out
}

// LookupTheme finds a built-in theme, or a custom one in dir/<name>.toml. Custom themes may inherit a built-in.
func LookupTheme(name, dir string) (Theme, []string, error) {
	if t, ok := findBuiltin(name); ok {
		return t, nil, nil
	}
	if dir == "" || strings.ContainsAny(name, `/\`) || name == "" || name[0] == '.' {
		return Theme{}, nil, fmt.Errorf("no theme %q (built-in: %s)", name, strings.Join(ThemeNames(), ", "))
	}
	var t Theme
	if _, err := toml.DecodeFile(filepath.Join(dir, name+".toml"), &t); err != nil {
		if os.IsNotExist(err) {
			return Theme{}, nil, fmt.Errorf("no theme %q: not built in, and no %s", name, filepath.Join(dir, name+".toml"))
		}
		return Theme{}, nil, fmt.Errorf("theme %q: %w", name, err)
	}
	t.Name = name
	if t.Inherit != "" {
		parent, ok := findBuiltin(t.Inherit)
		if !ok {
			return Theme{}, nil, fmt.Errorf("theme %q inherits %q, which is not a built-in theme", name, t.Inherit)
		}
		t = merge(parent, t)
	}
	if err := t.validate(); err != nil {
		return Theme{}, nil, fmt.Errorf("theme %q: %w", name, err)
	}
	return t, t.ContrastWarnings(), nil
}

// merge overlays the fields set in over onto base.
func merge(base, over Theme) Theme {
	pick := func(a, b string) string {
		if b != "" {
			return b
		}
		return a
	}
	base.Name = over.Name
	base.Dark = base.Dark || over.Dark
	base.Base, base.Surface, base.Border = pick(base.Base, over.Base), pick(base.Surface, over.Surface), pick(base.Border, over.Border)
	base.Focus, base.Text, base.Muted = pick(base.Focus, over.Focus), pick(base.Text, over.Text), pick(base.Muted, over.Muted)
	base.Accent, base.Me, base.Good = pick(base.Accent, over.Accent), pick(base.Me, over.Me), pick(base.Good, over.Good)
	base.Warn, base.Bad = pick(base.Warn, over.Warn), pick(base.Bad, over.Bad)
	return base
}

func (t Theme) roles() map[string]string {
	return map[string]string{"base": t.Base, "surface": t.Surface, "border": t.Border, "focus": t.Focus, "text": t.Text,
		"muted": t.Muted, "accent": t.Accent, "me": t.Me, "good": t.Good, "warn": t.Warn, "bad": t.Bad}
}

func (t Theme) validate() error {
	for role, v := range t.roles() {
		if v == "" {
			continue
		}
		if isHex(v) {
			continue
		}
		if n, err := strconv.Atoi(v); err == nil && n >= 0 && n <= 15 {
			continue
		}
		return fmt.Errorf("%s = %q: use #rrggbb or an ANSI colour number 0-15", role, v)
	}
	return nil
}

// ContrastWarnings reports role colours that are hard to read on the theme's background (WCAG 2 contrast: 4.5:1 for
// text, 3:1 for the rest). Only themes with a hex background can be checked.
func (t Theme) ContrastWarnings() []string {
	if !isHex(t.Base) {
		return nil
	}
	var out []string
	check := func(role, v string, minimum float64) {
		if r, err := theme.Contrast(v, t.Base); err == nil && r < minimum {
			out = append(out, fmt.Sprintf("%s %s on %s has contrast %.1f:1 (want %.1f:1)", role, v, t.Base, r, minimum))
		}
	}
	check("text", t.Text, 4.5)
	for _, r := range []struct {
		name, v string
	}{{"muted", t.Muted}, {"accent", t.Accent}, {"me", t.Me}, {"good", t.Good}, {"warn", t.Warn}, {"bad", t.Bad}, {"focus", t.Focus}} {
		check(r.name, r.v, 3)
	}
	return out
}

func isHex(s string) bool {
	_, err := theme.Contrast(s, s)
	return err == nil
}

// styles are the Lip Gloss styles built from a theme.
type styles struct {
	bg                              color.Color // nil: terminal background
	border, focused                 lipgloss.Style
	title, text, faint, me, them    lipgloss.Style
	selRow, selRowDim, status, good lipgloss.Style
	warn, bad                       lipgloss.Style
	btn, btnHover, hoverRow         lipgloss.Style
	menuBar, menuItem, menuBrand    lipgloss.Style
	overlay                         lipgloss.Style
	toast                           [4]lipgloss.Style // by level
}

func col(v string) color.Color {
	if v == "" {
		return nil
	}
	return lipgloss.Color(v)
}

// fg sets a foreground only when the role has a colour, so "mono" and unset roles keep the terminal's.
func fg(s lipgloss.Style, v string) lipgloss.Style {
	if c := col(v); c != nil {
		return s.Foreground(c)
	}
	return s
}

func newStyles(t Theme) styles {
	// The background is set for the whole terminal (View.BackgroundColor), not per style, so styled fragments never
	// leave gaps in another colour.
	base := lipgloss.NewStyle()
	box := base.Border(lipgloss.NormalBorder())
	s := styles{bg: col(t.Base)}
	s.border = fgBorder(box, t.Border)
	s.focused = fgBorder(box, t.Focus)
	if t.Focus == "" {
		s.focused = box.Bold(true)
	}
	s.text = fg(base, t.Text)
	s.title = fg(base, t.Text).Bold(true)
	s.faint = fg(base, t.Muted)
	if t.Muted == "" {
		s.faint = base.Faint(true)
	}
	s.me = fg(base, t.Me).Bold(true)
	s.them = fg(base, t.Accent).Bold(true)
	s.good = fg(base, t.Good)
	s.warn = fg(base, t.Warn).Bold(true)
	s.bad = fg(base, t.Bad).Bold(true)
	if c := col(t.Surface); c != nil {
		s.selRow = fg(lipgloss.NewStyle().Background(c), t.Text).Bold(true)
		s.status = fg(lipgloss.NewStyle().Background(c), t.Text)
	} else {
		s.selRow = lipgloss.NewStyle().Reverse(true)
		s.status = lipgloss.NewStyle().Reverse(true)
	}
	s.selRowDim = fg(base, t.Text).Bold(true).Underline(true)
	// Buttons and the menu: a filled surface; hover inverts to the focus colour. Without colours (mono, terminal
	// roles unset) they fall back to reverse video and underline, so they still read as buttons.
	if c := col(t.Surface); c != nil {
		s.btn = fg(lipgloss.NewStyle().Background(c), t.Text).Bold(true)
		s.menuBar = fg(lipgloss.NewStyle().Background(c), t.Text)
		s.menuItem = s.menuBar
		s.menuBrand = fg(lipgloss.NewStyle().Background(c), t.Accent).Bold(true)
	} else {
		s.btn = lipgloss.NewStyle().Reverse(true).Bold(true)
		s.menuBar = lipgloss.NewStyle().Reverse(true)
		s.menuItem = s.menuBar
		s.menuBrand = lipgloss.NewStyle().Reverse(true).Bold(true)
	}
	if f, b := col(t.Focus), col(t.Base); f != nil && b != nil {
		s.btnHover = lipgloss.NewStyle().Background(f).Foreground(b).Bold(true)
	} else {
		s.btnHover = lipgloss.NewStyle().Bold(true).Underline(true)
	}
	s.hoverRow = fg(base, t.Accent).Underline(true)
	s.overlay = fgBorder(box, t.Focus).Padding(0, 1)
	if b := col(t.Base); b != nil {
		s.overlay = s.overlay.Background(b).BorderBackground(b)
	}
	for l, role := range [...]string{t.Accent, t.Good, t.Warn, t.Bad} {
		ts := fg(fgBorder(lipgloss.NewStyle().Border(lipgloss.RoundedBorder()), role).Padding(0, 1), t.Text)
		if b := col(t.Base); b != nil {
			ts = ts.Background(b).BorderBackground(b)
		}
		if role == "" {
			ts = ts.Bold(level(l) == lvlErr)
		}
		s.toast[l] = ts
	}
	return s
}

func fgBorder(s lipgloss.Style, v string) lipgloss.Style {
	if c := col(v); c != nil {
		return s.BorderForeground(c)
	}
	return s
}
