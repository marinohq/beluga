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
	"sync"
	"syscall"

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
	Wallpaper    string `toml:"wallpaper" json:"wallpaper"`         // behind the conversation; "bubbles" (default), or "none"
	Bubbles      string `toml:"bubbles" json:"bubbles"`             // "round" (default), "soft", "square"
	TextSize     string `toml:"text_size" json:"text_size"`         // "normal" (default), "large", "larger"
	Compact      bool   `toml:"compact" json:"compact"`             // a denser contact list
	Onboarded    bool   `toml:"onboarded" json:"onboarded"`         // the welcome screens were finished or skipped
	BackupNudged bool   `toml:"backup_nudged" json:"backup_nudged"` // the recovery-file reminder was answered: never again
	// A recovery file was saved and nobody said its code is written down yet: the next start says so. The code itself is
	// never stored.
	RecoveryPending bool `toml:"recovery_pending" json:"recovery_pending"`
	// UpdatesOff stops the daily check for a newer Beluga (on unless turned off). UpdateDismissed is the newest version
	// whose notice was answered "Not now": it isn't shown again, a later version is.
	UpdatesOff      bool   `toml:"updates_off" json:"updates_off"`
	UpdateDismissed string `toml:"update_dismissed" json:"update_dismissed"`
	// Custom is the themes of one's own, read from their files (settings_themes.go). A save never takes it from here.
	Custom []CustomTheme `toml:"-" json:"custom"`

	// The rest is only in a save (SaveSettings). Set names the settings to change (JSON names); the others keep what is
	// on disk, so a window with an old view can't undo another's. SaveTheme and DeleteTheme are the only ways to write
	// or delete a theme file.
	Set         []string     `toml:"-" json:"set,omitempty"`
	SaveTheme   *CustomTheme `toml:"-" json:"save_theme,omitempty"`
	DeleteTheme string       `toml:"-" json:"delete_theme,omitempty"`
}

// SettingsVersion is the desktop.toml format version.
const SettingsVersion = 1

var (
	// Names of assets/brand/wallpapers/*.svg, the default first. A saved "none" stays none.
	wallpapers = []string{"bubbles", "carved", "chart", "depths", "signals", "waves", "none"}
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
	s.LightTheme = pickTheme(s.LightTheme, false)
	s.DarkTheme = pickTheme(s.DarkTheme, true)
	s.Set, s.SaveTheme, s.DeleteTheme = nil, nil, ""
	s.Custom = make([]CustomTheme, len(own))
	for i, t := range own {
		s.Custom[i] = customOf(t)
	}
	s.Accent = pick(s.Accent, accents)
	s.Wallpaper = pick(s.Wallpaper, wallpapers)
	s.Bubbles = pick(s.Bubbles, bubbles)
	s.TextSize = pick(s.TextSize, textSizes)
	if !validVersion(s.UpdateDismissed) {
		s.UpdateDismissed = ""
	}
	return s
}

// validVersion is a release version as the update check reports it ("0.1.0-alpha.7"): short, no odd characters.
func validVersion(v string) bool {
	if len(v) > 32 {
		return false
	}
	for _, r := range v {
		if (r < '0' || r > '9') && (r < 'a' || r > 'z') && r != '.' && r != '-' {
			return false
		}
	}
	return true
}

// pickTheme keeps a built-in of the wanted brightness, or any other theme ID: the file of a theme of one's own may be
// missing or damaged only for now. The page shows Beluga's colours meanwhile.
func pickTheme(id string, dark bool) string {
	if t, ok := theme.Lookup(id); ok && t.Dark == dark || !ok && theme.ValidID(id) {
		return id
	}
	if dark {
		return "beluga-dark"
	}
	return "beluga-light"
}

var (
	errNewer  = errors.New("these settings were written by a newer Beluga, so this one leaves them alone")
	errBroken = errors.New("these settings can't be understood")
)

// LoadSettings reads desktop.toml, or returns the defaults when it doesn't exist or can't be read.
func LoadSettings(path string) (Settings, error) {
	var s Settings
	if path == "" {
		return s.normalize(), nil
	}
	own := loadCustomThemes(path)
	b, err := os.ReadFile(filepath.Clean(path))
	if errors.Is(err, fs.ErrNotExist) {
		return s.normalize(own...), nil
	}
	if err != nil {
		return s.normalize(own...), fmt.Errorf("read %s: %w", filepath.Base(path), err)
	}
	// The version first: a newer file may hold other types.
	var v struct {
		Version int `toml:"version"`
	}
	_, verr := toml.Decode(string(b), &v)
	_, err = toml.Decode(string(b), &s)
	switch {
	case verr == nil && v.Version > SettingsVersion:
		if err != nil {
			s = Settings{}
		}
		return s.normalize(own...), errNewer
	case err != nil: // not TOML, or values of the wrong type
		return Settings{}.normalize(own...), fmt.Errorf("read %s: %w: %w", filepath.Base(path), errBroken, err)
	}
	return s.normalize(own...), nil
}

// plainly says in simple words what keeps the settings from being stored; the error underneath names folders and system
// calls. Errors with words of their own stay.
func plainly(err error) error {
	var pe *fs.PathError
	var le *os.LinkError
	if !errors.As(err, &pe) && !errors.As(err, &le) {
		return err
	}
	why := "Beluga can't use its settings folder"
	switch {
	case errors.Is(err, fs.ErrPermission), errors.Is(err, syscall.EROFS):
		why = "this computer doesn't let Beluga change its settings folder"
	case errors.Is(err, syscall.ENOSPC), errors.Is(err, syscall.EDQUOT):
		why = "the disk is full"
	}
	return settingsError{why, err}
}

type settingsError struct {
	why   string
	cause error
}

func (e settingsError) Error() string { return "Your settings couldn't be saved: " + e.why + "." }
func (e settingsError) Unwrap() error { return e.cause }

// moveAside keeps a settings file that can't be understood, next to the new one, under a name nothing has yet.
func moveAside(path string) error {
	for i := 1; i < 100; i++ {
		to := path + ".broken"
		if i > 1 {
			to = fmt.Sprintf("%s.broken-%d", path, i)
		}
		if _, err := os.Lstat(to); errors.Is(err, fs.ErrNotExist) {
			return os.Rename(path, to)
		}
	}
	return errBroken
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
	// A name of its own, so two saves never share one.
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("save settings: %w", err)
	}
	_, err = f.Write(buf.Bytes())
	if err = errors.Join(err, f.Close()); err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return fmt.Errorf("save settings: %w", err)
	}
	return nil
}

// Settings returns the app's settings (defaults when the file is missing or unreadable).
func (s *Service) Settings() Settings {
	st, _ := LoadSettings(s.SettingsPath) //nolint:errcheck // a broken file means defaults; saving rewrites it
	return st
}

// saving makes read, change and write one step: two windows' saves don't lose each other's change.
var saving sync.Mutex

// SaveSettings stores the settings named in st.Set (all of them when it is null) and at most one theme of one's own
// written and one deleted. A theme that can't be used refuses the whole save before anything is written. A settings
// file that can't be read is kept: a broken one is moved aside, a newer one refuses the save.
func (s *Service) SaveSettings(st Settings) (Settings, error) {
	next, err := s.saveSettings(st)
	return next, plainly(err)
}

func (s *Service) saveSettings(st Settings) (Settings, error) {
	if s.SettingsPath == "" { // in memory only (tests): the page is the only state
		if c := st.SaveTheme; c != nil {
			t, err := theme.New(c.ID, c.Name, c.Dark, c.Roles)
			return st.normalize(t), err
		}
		return st.normalize(), nil
	}
	saving.Lock()
	defer saving.Unlock()
	old, err := LoadSettings(s.SettingsPath)
	switch {
	case errors.Is(err, errBroken):
		if err := moveAside(s.SettingsPath); err != nil {
			return Settings{}, fmt.Errorf("save settings: %w", err)
		}
	case err != nil:
		return Settings{}, err
	}
	next := st
	if st.Set != nil {
		if next, err = overlay(old, st, st.Set); err != nil {
			return Settings{}, err
		}
	}
	if st.SaveTheme != nil {
		if err := saveTheme(s.SettingsPath, *st.SaveTheme); err != nil {
			return Settings{}, err
		}
	}
	if id := st.DeleteTheme; id != "" {
		if err := deleteTheme(s.SettingsPath, id); err != nil {
			return Settings{}, err
		}
		if next.LightTheme == id {
			next.LightTheme = ""
		}
		if next.DarkTheme == id {
			next.DarkTheme = ""
		}
	}
	next = next.normalize(loadCustomThemes(s.SettingsPath)...)
	return next, SaveSettings(s.SettingsPath, next)
}

// overlay is old with the settings named in keys (their JSON names) taken from st.
func overlay(old, st Settings, keys []string) (Settings, error) {
	for _, k := range keys {
		switch k {
		case "theme":
			old.Theme = st.Theme
		case "light_theme":
			old.LightTheme = st.LightTheme
		case "dark_theme":
			old.DarkTheme = st.DarkTheme
		case "accent":
			old.Accent = st.Accent
		case "reduce_motion":
			old.ReduceMotion = st.ReduceMotion
		case "wallpaper":
			old.Wallpaper = st.Wallpaper
		case "bubbles":
			old.Bubbles = st.Bubbles
		case "text_size":
			old.TextSize = st.TextSize
		case "compact":
			old.Compact = st.Compact
		case "onboarded":
			old.Onboarded = st.Onboarded
		case "backup_nudged":
			old.BackupNudged = st.BackupNudged
		case "recovery_pending":
			old.RecoveryPending = st.RecoveryPending
		case "updates_off":
			old.UpdatesOff = st.UpdatesOff
		case "update_dismissed":
			old.UpdateDismissed = st.UpdateDismissed
		default:
			return Settings{}, fmt.Errorf("%q is not a setting", k)
		}
	}
	return old, nil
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

// Receipts says whether read receipts are on (off by default; they work only when both sides turn them on).
type Receipts struct {
	On bool `json:"on"`
}

func (s *Service) Receipts() (Receipts, error) {
	var r Receipts
	return r, s.API.Call("receipts.get", nil, &r)
}

func (s *Service) SetReceipts(on bool) (Receipts, error) {
	var r Receipts
	return r, s.API.Call("receipts.set", map[string]any{"on": on}, &r)
}

func (s *Service) Nearby() (Nearby, error) {
	var n Nearby
	return n, s.API.Call("nearby.get", nil, &n)
}

func (s *Service) SetNearby(on bool) (Nearby, error) {
	var n Nearby
	return n, s.API.Call("nearby.set", map[string]any{"on": on}, &n)
}
