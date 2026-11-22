package tui

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"
)

// ConfigVersion is the tui.toml format version. Paths and keys stay stable within a version (lesson from k9s and
// lazygit, whose moved files broke users' setups).
const ConfigVersion = 1

// Config is tui.toml. Every field is optional; a missing file means defaults.
type Config struct {
	Version int    `toml:"version"`
	Theme   string `toml:"theme"`           // a built-in name or a file in themes/
	Clock   string `toml:"clock,omitempty"` // "24h" (default) or "12h"
	Mouse   *bool  `toml:"mouse,omitempty"` // default true
	// Notify: "off", "app" (default: a toast in the window) or "desktop" (also a desktop notification while the
	// window is in the background). NotifyText puts the message text into desktop notifications (default: only
	// "New message from …", since they can show on a lock screen).
	Notify     string `toml:"notify,omitempty"`
	NotifyText bool   `toml:"notify_text,omitempty"`
	// Keymap is a preset ("default", "vim", "emacs"); Keys rebinds actions, e.g. keys.send = ["ctrl+s"].
	Keymap  string              `toml:"keymap,omitempty"`
	Keys    map[string][]string `toml:"keys,omitempty"`
	Sidebar string              `toml:"sidebar,omitempty"` // "normal", "narrow", "hidden"
	// Accessible starts plain mode (as --plain): line by line, no full-screen drawing, for screen readers.
	Accessible bool `toml:"accessible,omitempty"`
}

// SaveConfig writes tui.toml (mode 0600, directory 0700).
func SaveConfig(path string, c Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("save settings: %w", err)
	}
	var buf bytes.Buffer
	buf.WriteString("# beluga-tui settings (also editable here; see beluga-tui --print-paths)\n")
	if err := toml.NewEncoder(&buf).Encode(c); err != nil {
		return fmt.Errorf("save settings: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0o600); err != nil {
		return fmt.Errorf("save settings: %w", err)
	}
	return os.Rename(tmp, path)
}

// ConfigDir is $XDG_CONFIG_HOME/beluga (else ~/.config/beluga).
func ConfigDir() string {
	if d := os.Getenv("XDG_CONFIG_HOME"); d != "" {
		return filepath.Join(d, "beluga")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "beluga")
}

// ConfigPath and ThemesDir are where tui.toml and custom themes live.
func ConfigPath() string { return filepath.Join(ConfigDir(), "tui.toml") }
func ThemesDir() string  { return filepath.Join(ConfigDir(), "themes") }

// LoadConfig reads tui.toml, or returns defaults when it doesn't exist.
func LoadConfig(path string) (Config, error) {
	var c Config
	md, err := toml.DecodeFile(path, &c)
	if errors.Is(err, fs.ErrNotExist) {
		return Config{Version: ConfigVersion}, nil
	}
	if err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	if c.Version > ConfigVersion {
		return Config{}, fmt.Errorf("%s: version %d is newer than this beluga-tui understands (%d)", path, c.Version, ConfigVersion)
	}
	if c.Notify != "" && c.Notify != "off" && c.Notify != "app" && c.Notify != "desktop" {
		return Config{}, fmt.Errorf("%s: notify must be \"off\", \"app\" or \"desktop\"", path)
	}
	if c.Sidebar != "" && c.Sidebar != "normal" && c.Sidebar != "narrow" && c.Sidebar != "hidden" {
		return Config{}, fmt.Errorf("%s: sidebar must be \"normal\", \"narrow\" or \"hidden\"", path)
	}
	if _, err := NewKeymap(c.Keymap, c.Keys); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	if c.Clock != "" && c.Clock != "24h" && c.Clock != "12h" {
		return Config{}, fmt.Errorf("%s: clock must be \"24h\" or \"12h\"", path)
	}
	if keys := md.Undecoded(); len(keys) > 0 {
		return Config{}, fmt.Errorf("%s: unknown setting %q", path, keys[0].String())
	}
	return c, nil
}

// ResolveTheme picks the theme: the flag, else tui.toml, else "terminal"; NO_COLOR forces "mono" unless a theme
// was named explicitly on the command line.
func ResolveTheme(flagTheme string, c Config) (Theme, []string, error) {
	name := flagTheme
	if name == "" {
		if _, ok := os.LookupEnv("NO_COLOR"); ok {
			name = "mono"
		} else if c.Theme != "" {
			name = c.Theme
		} else {
			name = "terminal"
		}
	}
	return LookupTheme(name, ThemesDir())
}
