// Package theme is the one colour-theme format shared by the terminal, desktop and Android apps
// (assets/brand/themes/README.md). A theme is data: named roles, "#rrggbb" values, and a contrast gate every theme
// must pass, built-in or custom.
package theme

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

//go:generate sh -c "rm -f builtin/*.json && cp ../../../assets/brand/themes/*.json builtin/"

//go:embed builtin/*.json
var files embed.FS

const (
	// Format and Version identify a theme file.
	Format  = "beluga-theme"
	Version = 1
	// AA is the WCAG 2 minimum for body text; Large is the one for large text and graphics.
	AA    = 4.5
	Large = 3.0
	// Edge is the least difference at which a bubble, a selected row or a line still shows against what is behind it.
	Edge = 1.15
	// MaxSize is the largest theme file Parse reads.
	MaxSize = 16 << 10
)

// Groups in display order.
const (
	GroupBeluga    = "beluga"
	GroupCommunity = "community"
	GroupMine      = "mine"
)

// Roles are the colours of a theme, by what they are used for. Every value is "#rrggbb".
type Roles struct {
	Bg          string `json:"bg"`
	Panel       string `json:"panel"`
	Line        string `json:"line"`
	Text        string `json:"text"`
	Muted       string `json:"muted"`
	Accent      string `json:"accent"`
	OnAccent    string `json:"onAccent"`
	InBubble    string `json:"inBubble"`
	OutBubble   string `json:"outBubble"`
	OnOutBubble string `json:"onOutBubble"`
	Me          string `json:"me"`
	Ok          string `json:"ok"`
	Warn        string `json:"warn"`
	WarnBg      string `json:"warnBg"`
	Danger      string `json:"danger"`
	Focus       string `json:"focus"`
	Hover       string `json:"hover"`
}

// RoleNames lists every role, in the order the README does.
var RoleNames = []string{"bg", "panel", "line", "text", "muted", "accent", "onAccent", "inBubble", "outBubble",
	"onOutBubble", "me", "ok", "warn", "warnBg", "danger", "focus", "hover"}

func (r *Roles) field(name string) *string {
	switch name {
	case "bg":
		return &r.Bg
	case "panel":
		return &r.Panel
	case "line":
		return &r.Line
	case "text":
		return &r.Text
	case "muted":
		return &r.Muted
	case "accent":
		return &r.Accent
	case "onAccent":
		return &r.OnAccent
	case "inBubble":
		return &r.InBubble
	case "outBubble":
		return &r.OutBubble
	case "onOutBubble":
		return &r.OnOutBubble
	case "me":
		return &r.Me
	case "ok":
		return &r.Ok
	case "warn":
		return &r.Warn
	case "warnBg":
		return &r.WarnBg
	case "danger":
		return &r.Danger
	case "focus":
		return &r.Focus
	case "hover":
		return &r.Hover
	}
	return nil
}

// Get returns a role's colour, "" for an unknown role.
func (r Roles) Get(name string) string {
	if p := r.field(name); p != nil {
		return *p
	}
	return ""
}

// Theme is one colour theme. Roles is complete: what a custom theme leaves out comes from Inherit.
type Theme struct {
	ID      string
	Name    string
	Group   string
	Dark    bool
	Pair    string // the theme of the other brightness that goes with this one
	Inherit string // custom themes: the built-in this one starts from
	Roles   Roles
}

// file is the JSON form. Roles is a map so that unknown (or differently spelled) role names are refused.
type file struct {
	Format  string            `json:"format"`
	Version int               `json:"version"`
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Group   string            `json:"group"`
	Dark    *bool             `json:"dark,omitempty"`
	Pair    string            `json:"pair,omitempty"`
	Inherit string            `json:"inherit,omitempty"`
	Roles   map[string]string `json:"roles"`
}

var (
	idRe  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
	hexRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
)

// deviceRe are names Windows keeps for devices, with any extension.
var deviceRe = regexp.MustCompile(`^(con|prn|aux|nul|(com|lpt)[0-9])$`)

// ValidID reports whether s can be a theme ID, which is also its file name.
func ValidID(s string) bool { return idRe.MatchString(s) && !deviceRe.MatchString(s) }

// Parse reads and checks one custom theme: the format, every key, every colour and the contrast gate. The result is
// always in the "mine" group, and it can't take a built-in's ID, so it can't pass for one.
func Parse(b []byte) (Theme, error) {
	if len(b) > MaxSize {
		return Theme{}, errors.New("theme: the file is too large")
	}
	if err := strictKeys(b); err != nil {
		return Theme{}, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	var f file
	if err := dec.Decode(&f); err != nil {
		return Theme{}, fmt.Errorf("theme: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return Theme{}, errors.New("theme: data after the theme")
	}
	if f.Format != Format {
		return Theme{}, errors.New("theme: not a Beluga theme")
	}
	if f.Version != Version {
		return Theme{}, fmt.Errorf("theme: version %d is not supported (want %d)", f.Version, Version)
	}
	if _, taken := Lookup(f.ID); taken {
		return Theme{}, fmt.Errorf("theme: %q is a built-in theme; give yours another ID", f.ID)
	}
	if slices.ContainsFunc(builtins, func(b Theme) bool { return strings.EqualFold(nameKey(b.Name), nameKey(f.Name)) }) {
		return Theme{}, fmt.Errorf("theme: %q is the name of a built-in theme", f.Name)
	}
	t := Theme{ID: f.ID, Name: f.Name, Group: GroupMine, Pair: f.Pair, Inherit: f.Inherit}
	if f.Inherit != "" {
		p, ok := Lookup(f.Inherit)
		if !ok {
			return Theme{}, fmt.Errorf("theme: inherits %q, which is not a built-in theme", f.Inherit)
		}
		t.Roles, t.Dark = p.Roles, p.Dark
	}
	if f.Dark != nil {
		t.Dark = *f.Dark
	}
	for name, v := range f.Roles {
		p := t.Roles.field(name)
		if p == nil {
			return Theme{}, fmt.Errorf("theme: unknown role %q", name)
		}
		*p = strings.ToLower(v)
	}
	return t, t.Validate()
}

var fileKeys = []string{"format", "version", "id", "name", "group", "dark", "pair", "inherit", "roles"}

// strictKeys refuses unknown, repeated or differently spelled keys. encoding/json alone matches keys without case and
// keeps the last of a repeated one, so two apps could read one file differently.
func strictKeys(b []byte) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return errors.New("theme: not a JSON object")
	}
	if err := objectKeys(dec, fileKeys); err != nil {
		return err
	}
	if _, err := dec.Token(); err != nil { // the closing brace
		return fmt.Errorf("theme: %w", err)
	}
	return nil
}

// objectKeys reads the members of an object up to its closing brace.
func objectKeys(dec *json.Decoder, allowed []string) error {
	seen := map[string]bool{}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return fmt.Errorf("theme: %w", err)
		}
		k, _ := t.(string)
		if !slices.Contains(allowed, k) || seen[k] {
			return fmt.Errorf("theme: unknown or repeated key %q", k)
		}
		seen[k] = true
		v, err := dec.Token()
		if err != nil {
			return fmt.Errorf("theme: %w", err)
		}
		if d, nested := v.(json.Delim); nested {
			if k != "roles" || d != '{' {
				return fmt.Errorf("theme: %s must not be an object or a list", k)
			}
			if err := objectKeys(dec, RoleNames); err != nil {
				return err
			}
			if _, err := dec.Token(); err != nil {
				return fmt.Errorf("theme: %w", err)
			}
		}
	}
	return nil
}

// New is a custom theme from its parts, checked like a parsed one.
func New(id, name string, dark bool, roles map[string]string) (Theme, error) {
	b, err := json.Marshal(file{Format: Format, Version: Version, ID: id, Name: name, Group: GroupMine, Dark: &dark, Roles: roles})
	if err != nil {
		return Theme{}, fmt.Errorf("theme: %w", err)
	}
	return Parse(b)
}

// JSON is the theme as a file Parse reads, with every role written out.
func (t Theme) JSON() ([]byte, error) {
	roles := make(map[string]string, len(RoleNames))
	for _, n := range RoleNames {
		roles[n] = t.Roles.Get(n)
	}
	b, err := json.MarshalIndent(file{
		Format: Format, Version: Version, ID: t.ID, Name: t.Name, Group: t.Group, Dark: &t.Dark, Pair: t.Pair, Roles: roles,
	}, "", "  ")
	return append(b, '\n'), err
}

// Validate reports why a theme can't be used: a bad ID, name, group or colour, a missing role, or the first failing
// contrast pair.
func (t Theme) Validate() error {
	switch {
	case !ValidID(t.ID):
		return fmt.Errorf("theme: %q is not a theme ID (a-z, 0-9 and -, at most 40)", t.ID)
	case !validName(t.Name):
		return errors.New("theme: the name is empty, too long or has control characters")
	case !slices.Contains([]string{GroupBeluga, GroupCommunity, GroupMine}, t.Group):
		return fmt.Errorf("theme: unknown group %q", t.Group)
	case t.Pair != "" && !ValidID(t.Pair):
		return fmt.Errorf("theme: pair %q is not a theme ID", t.Pair)
	}
	for _, name := range RoleNames {
		v := t.Roles.Get(name)
		if v == "" {
			return fmt.Errorf("theme: role %s is not set (set it, or inherit a built-in)", name)
		}
		if !hexRe.MatchString(v) {
			return fmt.Errorf("theme: %s = %q: use #rrggbb", name, v)
		}
	}
	if issues := t.Check(); len(issues) > 0 {
		return errors.New("theme: " + issues[0].String())
	}
	return nil
}

// invisible are letters and symbols that show nothing, and the mark of damaged text.
const invisible = "\u115f\u1160\u3164\uffa0\u2800\ufffd"

// nameKey is what is left of a name when spaces, accents and marks that only change how a letter is drawn don't count,
// to tell names apart that look alike (compare with EqualFold). é is the only accented letter the built-in names have.
func nameKey(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r), unicode.In(r, unicode.Mn):
			return -1
		case r == 'é', r == 'É':
			return 'e'
		case r >= 0xff01 && r <= 0xff5e: // full-width letters
			return r - 0xfee0
		}
		return r
	}, s)
}

func validName(s string) bool {
	if nameKey(s) == "" || utf8.RuneCountInString(s) > 40 || !utf8.ValidString(s) {
		return false
	}
	return !strings.ContainsFunc(s, func(r rune) bool {
		return unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) || strings.ContainsRune(invisible, r)
	})
}

// pairs is the contrast gate: every text and background the apps draw together, and the
// edges that must show (README "Contrast gate").
var pairs = []struct {
	fg, bg string
	least  float64
}{
	{"text", "bg", AA}, {"text", "panel", AA}, {"text", "inBubble", AA}, {"text", "hover", AA}, {"text", "warnBg", AA},
	{"muted", "bg", AA}, {"muted", "panel", AA}, {"muted", "inBubble", AA}, {"muted", "hover", AA}, {"accent", "bg", AA},
	{"accent", "panel", AA}, {"accent", "inBubble", AA}, {"onAccent", "accent", AA}, {"onOutBubble", "outBubble", AA}, {"ok", "bg", AA},
	{"ok", "panel", AA}, {"ok", "inBubble", AA}, {"ok", "hover", AA}, {"danger", "hover", AA}, {"danger", "bg", AA}, {"danger", "panel", AA}, {"warn", "bg", AA},
	{"warn", "panel", AA}, {"warn", "warnBg", AA},
	{"me", "bg", Large}, {"focus", "bg", Large}, {"focus", "panel", Large},
	{"inBubble", "bg", Edge}, {"inBubble", "panel", Edge}, {"outBubble", "bg", Edge}, {"line", "bg", Edge},
}

// Issue is one pair that is hard to read.
type Issue struct {
	Fg, Bg      string
	Got, Wanted float64
}

func (i Issue) String() string {
	return fmt.Sprintf("%s on %s has contrast %.2f:1 (needs %.2f:1)", i.Fg, i.Bg, i.Got, i.Wanted)
}

// Check returns every pair below the contrast gate.
func (t Theme) Check() []Issue {
	var out []Issue
	for _, p := range pairs {
		if r, err := Contrast(t.Roles.Get(p.fg), t.Roles.Get(p.bg)); err != nil || r < p.least {
			out = append(out, Issue{p.fg, p.bg, r, p.least})
		}
	}
	return out
}

// Contrast is the WCAG 2 contrast ratio of two "#rrggbb" colours, 1 to 21.
func Contrast(a, b string) (float64, error) {
	la, err := luminance(a)
	if err != nil {
		return 0, err
	}
	lb, err := luminance(b)
	if err != nil {
		return 0, err
	}
	return (max(la, lb) + 0.05) / (min(la, lb) + 0.05), nil
}

func luminance(s string) (float64, error) {
	if !hexRe.MatchString(s) {
		return 0, fmt.Errorf("theme: %q is not a #rrggbb colour", s)
	}
	n, err := strconv.ParseUint(s[1:], 16, 32)
	if err != nil {
		return 0, err
	}
	lin := func(v uint64) float64 {
		c := float64(v&0xff) / 255
		if c <= 0.03928 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(n>>16) + 0.7152*lin(n>>8) + 0.0722*lin(n), nil
}

// builtins is parsed once; a broken built-in is a build error the tests catch, so it panics.
var builtins = load()

func load() []Theme {
	names, err := files.ReadDir("builtin")
	if err != nil {
		panic(err)
	}
	var out []Theme
	for _, n := range names {
		b, err := files.ReadFile("builtin/" + n.Name())
		if err != nil {
			panic(err)
		}
		t, err := parseBuiltin(b)
		if err != nil {
			panic(n.Name() + ": " + err.Error())
		}
		out = append(out, t)
	}
	slices.SortFunc(out, compare)
	return out
}

// parseBuiltin decodes without the contrast gate or inheritance, so that package init needs no lookup; the tests
// validate every built-in.
func parseBuiltin(b []byte) (Theme, error) {
	var f file
	if err := json.Unmarshal(b, &f); err != nil {
		return Theme{}, err
	}
	t := Theme{ID: f.ID, Name: f.Name, Group: f.Group, Dark: f.Dark != nil && *f.Dark, Pair: f.Pair}
	for name, v := range f.Roles {
		p := t.Roles.field(name)
		if p == nil {
			return Theme{}, fmt.Errorf("unknown role %q", name)
		}
		*p = v
	}
	return t, nil
}

// compare orders themes for a picker: group by group, Beluga light and dark first, then by name.
func compare(a, b Theme) int {
	rank := func(t Theme) int {
		switch {
		case t.ID == "beluga-light":
			return 0
		case t.ID == "beluga-dark":
			return 1
		case t.Group == GroupBeluga:
			return 2
		}
		return 3
	}
	if d := rank(a) - rank(b); d != 0 {
		return d
	}
	return strings.Compare(a.Name, b.Name)
}

// Builtins lists the built-in themes in display order.
func Builtins() []Theme { return slices.Clone(builtins) }

// Lookup finds a built-in theme by ID.
func Lookup(id string) (Theme, bool) {
	i := slices.IndexFunc(builtins, func(t Theme) bool { return t.ID == id })
	if i < 0 {
		return Theme{}, false
	}
	return builtins[i], true
}
