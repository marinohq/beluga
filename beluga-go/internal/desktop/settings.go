package desktop

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/marinohq/beluga/beluga-go/internal/client"
	"github.com/marinohq/beluga/beluga-go/internal/config"
	"github.com/marinohq/beluga/beluga-go/internal/theme"
)

// G4: first run, the Nearby switch, local names and a small Appearance page. Plan §7, §9.

// Settings is desktop.toml: how the app looks, and whether the welcome screens were shown. It is local to this app;
// the node keeps what the protocol needs (name, nearby mode). Every field is optional.
type Settings struct {
	Version int    `toml:"version" json:"version"`
	Theme   string `toml:"theme" json:"theme"` // "system" (default), "light", "dark"
	// The colour themes (internal/theme IDs) used while the window is light and while it is dark.
	LightTheme   string `toml:"light_theme" json:"light_theme"`
	DarkTheme    string `toml:"dark_theme" json:"dark_theme"`
	Accent       string `toml:"accent" json:"accent"`               // "blue" (default), "deep"; the Beluga light and dark themes only
	ReduceMotion bool   `toml:"reduce_motion" json:"reduce_motion"` // no animations, whatever the desktop says
	Wallpaper    string `toml:"wallpaper" json:"wallpaper"`         // behind the conversation; "none" (default)
	Bubbles      string `toml:"bubbles" json:"bubbles"`             // "round" (default), "soft", "square"
	TextSize     string `toml:"text_size" json:"text_size"`         // "normal" (default), "large", "larger"
	Compact      bool   `toml:"compact" json:"compact"`             // a denser contact list
	Onboarded    bool   `toml:"onboarded" json:"onboarded"`         // the welcome screens were finished or skipped
	BackupNudged bool   `toml:"backup_nudged" json:"backup_nudged"` // the recovery-file reminder was answered: never again
	// Custom is the themes of one's own, kept as files (settings_themes.go). In a save, null leaves them as they are.
	Custom []CustomTheme `toml:"-" json:"custom"`
}

// SettingsVersion is the desktop.toml format version.
const SettingsVersion = 1

var (
	// Names of assets/brand/wallpapers/*.svg.
	wallpapers = []string{"none", "bubbles", "carved", "chart", "depths", "signals", "waves"}
	bubbles    = []string{"round", "soft", "square"}
	themes     = []string{"system", "light", "dark"}
	accents    = []string{"blue", "deep"}
	textSizes  = []string{"normal", "large", "larger"}
)

// SettingsPath is where the app keeps desktop.toml (next to tui.toml).
func SettingsPath() string { return filepath.Join(config.DefaultConfigDir(), "desktop.toml") }

// normalize replaces unknown values with the defaults, so a hand-edited file can't break the window.
func (s Settings) normalize(own ...theme.Theme) Settings {
	pick := func(v string, allowed []string) string {
		if slices.Contains(allowed, v) {
			return v
		}
		return allowed[0]
	}
	s.Version = SettingsVersion
	s.Theme = pick(s.Theme, themes)
	s.LightTheme = pickTheme(s.LightTheme, false, own)
	s.DarkTheme = pickTheme(s.DarkTheme, true, own)
	s.Custom = make([]CustomTheme, len(own))
	for i, t := range own {
		s.Custom[i] = customOf(t)
	}
	s.Accent = pick(s.Accent, accents)
	s.Wallpaper = pick(s.Wallpaper, wallpapers)
	s.Bubbles = pick(s.Bubbles, bubbles)
	s.TextSize = pick(s.TextSize, textSizes)
	return s
}

// pickTheme keeps a theme that exists and has the wanted brightness, else the Beluga one.
func pickTheme(id string, dark bool, own []theme.Theme) string {
	if t, ok := theme.Lookup(id); ok && t.Dark == dark {
		return id
	}
	if slices.ContainsFunc(own, func(t theme.Theme) bool { return t.ID == id && t.Dark == dark }) {
		return id
	}
	if dark {
		return "beluga-dark"
	}
	return "beluga-light"
}

// LoadSettings reads desktop.toml, or returns the defaults when it doesn't exist.
func LoadSettings(path string) (Settings, error) {
	var s Settings
	if path == "" {
		return s.normalize(), nil
	}
	own := loadCustomThemes(themesDir(path))
	if _, err := toml.DecodeFile(path, &s); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Settings{}.normalize(own...), fmt.Errorf("read %s: %w", filepath.Base(path), err)
	}
	return s.normalize(own...), nil
}

// SaveSettings writes desktop.toml (mode 0600, directory 0700) through a temporary file. The settings must be
// normalized.
func SaveSettings(path string, s Settings) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("save settings: %w", err)
	}
	var buf bytes.Buffer
	buf.WriteString("# Beluga desktop app settings\n")
	if err := toml.NewEncoder(&buf).Encode(s); err != nil {
		return fmt.Errorf("save settings: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0o600); err != nil {
		return fmt.Errorf("save settings: %w", err)
	}
	return os.Rename(tmp, path)
}

// Settings returns the app's settings (defaults when the file is missing or unreadable).
func (s *Service) Settings() Settings {
	st, _ := LoadSettings(s.SettingsPath) //nolint:errcheck // a broken file means defaults; saving rewrites it
	return st
}

// SaveSettings stores the app's settings and custom themes. A theme that can't be used refuses the whole save, before
// anything is written; nothing is written when the app runs without a settings file.
func (s *Service) SaveSettings(st Settings) (Settings, error) {
	own, err := checkCustomThemes(st.Custom)
	if err != nil {
		return Settings{}, err
	}
	if s.SettingsPath == "" {
		return st.normalize(own...), nil
	}
	dir := themesDir(s.SettingsPath)
	if st.Custom == nil {
		own = loadCustomThemes(dir)
	} else if err := saveCustomThemes(dir, own); err != nil {
		return Settings{}, err
	}
	st = st.normalize(own...)
	return st, SaveSettings(s.SettingsPath, st)
}

// SetName sets the name new contacts see (profile.set); empty clears it.
func (s *Service) SetName(name string) (Info, error) {
	name = strings.TrimSpace(name)
	if err := checkName(name); err != nil {
		return Info{}, err
	}
	if err := s.API.Call("profile.set", map[string]any{"name": name}, nil); err != nil {
		return Info{}, err
	}
	return s.Info()
}

// RenameContact gives a contact a name only you see (contact.rename).
func (s *Service) RenameContact(short, name string) (client.Contact, error) {
	if !shortRe.MatchString(short) {
		return client.Contact{}, errors.New("not a contact ID")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return client.Contact{}, errors.New("type a name")
	}
	if err := checkName(name); err != nil {
		return client.Contact{}, err
	}
	var c client.Contact
	if err := s.API.Call("contact.rename", map[string]any{"contact": short, "name": name}, &c); err != nil {
		return client.Contact{}, err
	}
	cleanContact(&c)
	return c, nil
}

// Nearby is the state of the Nearby switch.
type Nearby struct {
	On        bool `json:"on"`
	Available bool `json:"available"`
}

func (s *Service) Nearby() (Nearby, error) {
	var n Nearby
	return n, s.API.Call("nearby.get", nil, &n)
}

func (s *Service) SetNearby(on bool) (Nearby, error) {
	var n Nearby
	return n, s.API.Call("nearby.set", map[string]any{"on": on}, &n)
}
