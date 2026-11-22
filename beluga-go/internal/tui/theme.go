package tui

import (
	"fmt"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/BurntSushi/toml"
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

// builtin holds the palettes that ship with Beluga, each mapped to the roles from its published palette. On the light
// themes the palettes' yellows and greens are too faint for text on their own background (2.0-3.0:1), so those roles
// use a darker shade of the same hue; TestBuiltinThemesReadable keeps every theme at WCAG 4.5:1 text, 3:1 the rest.
var builtin = []Theme{
	{Name: "terminal", Border: "8", Focus: "4", Text: "", Muted: "8", Accent: "4", Me: "5", Good: "2", Warn: "3", Bad: "1"},
	{Name: "balu", Dark: true, Base: "#1F2A3C", Surface: "#2C3B54", Border: "#70B4DD", Focus: "#7ED3FC", Text: "#EFFFFF", Muted: "#A7C4D8", Accent: "#7ED3FC", Me: "#A7E4FD", Good: "#7EE0A8", Warn: "#F5D76E", Bad: "#FF8A8A"},
	{Name: "balu-light", Base: "#EFFFFF", Surface: "#A7E4FD", Border: "#70B4DD", Focus: "#3475D9", Text: "#1F2A3C", Muted: "#4A5A70", Accent: "#3475D9", Me: "#1F2A3C", Good: "#1E7A4A", Warn: "#8A5A00", Bad: "#B3261E"},
	{Name: "catppuccin-latte", Base: "#eff1f5", Surface: "#ccd0da", Border: "#9ca0b0", Focus: "#1e66f5", Text: "#4c4f69", Muted: "#6c6f85", Accent: "#1e66f5", Me: "#8839ef", Good: "#2f7d1e", Warn: "#b26a00", Bad: "#d20f39"},
	{Name: "catppuccin-frappe", Dark: true, Base: "#303446", Surface: "#414559", Border: "#737994", Focus: "#8caaee", Text: "#c6d0f5", Muted: "#a5adce", Accent: "#8caaee", Me: "#ca9ee6", Good: "#a6d189", Warn: "#e5c890", Bad: "#e78284"},
	{Name: "catppuccin-macchiato", Dark: true, Base: "#24273a", Surface: "#363a4f", Border: "#6e738d", Focus: "#8aadf4", Text: "#cad3f5", Muted: "#a5adcb", Accent: "#8aadf4", Me: "#c6a0f6", Good: "#a6da95", Warn: "#eed49f", Bad: "#ed8796"},
	{Name: "catppuccin-mocha", Dark: true, Base: "#1e1e2e", Surface: "#313244", Border: "#6c7086", Focus: "#89b4fa", Text: "#cdd6f4", Muted: "#a6adc8", Accent: "#89b4fa", Me: "#cba6f7", Good: "#a6e3a1", Warn: "#f9e2af", Bad: "#f38ba8"},
	{Name: "nord", Dark: true, Base: "#2e3440", Surface: "#3b4252", Border: "#4c566a", Focus: "#88c0d0", Text: "#eceff4", Muted: "#d8dee9", Accent: "#88c0d0", Me: "#b48ead", Good: "#a3be8c", Warn: "#ebcb8b", Bad: "#bf616a"},
	{Name: "gruvbox-dark", Dark: true, Base: "#282828", Surface: "#3c3836", Border: "#665c54", Focus: "#83a598", Text: "#ebdbb2", Muted: "#a89984", Accent: "#83a598", Me: "#d3869b", Good: "#b8bb26", Warn: "#fabd2f", Bad: "#fb4934"},
	{Name: "gruvbox-light", Base: "#fbf1c7", Surface: "#ebdbb2", Border: "#a89984", Focus: "#076678", Text: "#3c3836", Muted: "#665c54", Accent: "#076678", Me: "#8f3f71", Good: "#79740e", Warn: "#b57614", Bad: "#9d0006"},
	{Name: "dracula", Dark: true, Base: "#282a36", Surface: "#44475a", Border: "#6272a4", Focus: "#bd93f9", Text: "#f8f8f2", Muted: "#a4acc4", Accent: "#8be9fd", Me: "#ff79c6", Good: "#50fa7b", Warn: "#f1fa8c", Bad: "#ff5555"},
	{Name: "tokyo-night", Dark: true, Base: "#1a1b26", Surface: "#292e42", Border: "#414868", Focus: "#7aa2f7", Text: "#c0caf5", Muted: "#a9b1d6", Accent: "#7aa2f7", Me: "#bb9af7", Good: "#9ece6a", Warn: "#e0af68", Bad: "#f7768e"},
	{Name: "solarized-dark", Dark: true, Base: "#002b36", Surface: "#073642", Border: "#586e75", Focus: "#268bd2", Text: "#93a1a1", Muted: "#839496", Accent: "#268bd2", Me: "#d33682", Good: "#859900", Warn: "#b58900", Bad: "#dc322f"},
	{Name: "solarized-light", Base: "#fdf6e3", Surface: "#eee8d5", Border: "#93a1a1", Focus: "#268bd2", Text: "#586e75", Muted: "#657b83", Accent: "#268bd2", Me: "#d33682", Good: "#6b7a00", Warn: "#8f6c00", Bad: "#dc322f"},
	{Name: "rose-pine", Dark: true, Base: "#191724", Surface: "#26233a", Border: "#6e6a86", Focus: "#c4a7e7", Text: "#e0def4", Muted: "#908caa", Accent: "#9ccfd8", Me: "#c4a7e7", Good: "#31748f", Warn: "#f6c177", Bad: "#eb6f92"},
	{Name: "rose-pine-dawn", Base: "#faf4ed", Surface: "#f2e9e1", Border: "#9893a5", Focus: "#907aa9", Text: "#575279", Muted: "#797593", Accent: "#286983", Me: "#907aa9", Good: "#286983", Warn: "#b06d12", Bad: "#b4637a"},
	{Name: "everforest", Dark: true, Base: "#2d353b", Surface: "#343f44", Border: "#475258", Focus: "#a7c080", Text: "#d3c6aa", Muted: "#9da9a0", Accent: "#7fbbb3", Me: "#d699b6", Good: "#a7c080", Warn: "#dbbc7f", Bad: "#e67e80"},
	{Name: "kanagawa", Dark: true, Base: "#1f1f28", Surface: "#2a2a37", Border: "#54546d", Focus: "#7e9cd8", Text: "#dcd7ba", Muted: "#a6a69c", Accent: "#7e9cd8", Me: "#957fb8", Good: "#98bb6c", Warn: "#e6c384", Bad: "#e46876"},
	{Name: "one-dark", Dark: true, Base: "#282c34", Surface: "#2c323c", Border: "#3e4451", Focus: "#61afef", Text: "#abb2bf", Muted: "#8b929e", Accent: "#61afef", Me: "#c678dd", Good: "#98c379", Warn: "#e5c07b", Bad: "#e06c75"},
	{Name: "high-contrast", Dark: true, Base: "#000000", Surface: "#303030", Border: "#ffffff", Focus: "#ffff00", Text: "#ffffff", Muted: "#d0d0d0", Accent: "#00ffff", Me: "#ffffff", Good: "#00ff00", Warn: "#ffff00", Bad: "#ff6060"},
	{Name: "mono"}, // no colours at all: what NO_COLOR selects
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
	if i := slices.IndexFunc(builtin, func(t Theme) bool { return t.Name == name }); i >= 0 {
		return builtin[i], nil, nil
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
		i := slices.IndexFunc(builtin, func(b Theme) bool { return b.Name == t.Inherit })
		if i < 0 {
			return Theme{}, nil, fmt.Errorf("theme %q inherits %q, which is not a built-in theme", name, t.Inherit)
		}
		t = merge(builtin[i], t)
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
		if _, ok := hexRGB(v); ok {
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
	bg, ok := hexRGB(t.Base)
	if !ok {
		return nil
	}
	var out []string
	check := func(role, v string, minimum float64) {
		if c, ok := hexRGB(v); ok {
			if r := contrast(c, bg); r < minimum {
				out = append(out, fmt.Sprintf("%s %s on %s has contrast %.1f:1 (want %.1f:1)", role, v, t.Base, r, minimum))
			}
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

func hexRGB(s string) ([3]float64, bool) {
	if len(s) != 7 || s[0] != '#' {
		return [3]float64{}, false
	}
	var rgb [3]float64
	for i := range 3 {
		v, err := strconv.ParseUint(s[1+2*i:3+2*i], 16, 8)
		if err != nil {
			return [3]float64{}, false
		}
		rgb[i] = float64(v) / 255
	}
	return rgb, true
}

func luminance(c [3]float64) float64 {
	lin := func(v float64) float64 {
		if v <= 0.03928 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c[0]) + 0.7152*lin(c[1]) + 0.0722*lin(c[2])
}

func contrast(a, b [3]float64) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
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
