package config

import (
	"os"
	"path/filepath"
	"runtime"
)

// DefaultDataDir is where a node keeps its identity, store and socket (spec/local-api.md): $XDG_DATA_HOME/beluga
// when that is set, else the system's usual place: %LOCALAPPDATA%\Beluga on Windows, ~/Library/Application
// Support/Beluga on macOS, ~/.local/share/beluga elsewhere (Linux, the BSDs, Android).
func DefaultDataDir() string {
	if d := os.Getenv("XDG_DATA_HOME"); d != "" {
		return filepath.Join(d, "beluga")
	}
	switch runtime.GOOS {
	case "windows":
		if d := os.Getenv("LOCALAPPDATA"); d != "" {
			return filepath.Join(d, "Beluga")
		}
	case "darwin", "ios":
		if d, err := os.UserConfigDir(); err == nil { // ~/Library/Application Support
			return filepath.Join(d, "Beluga")
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "beluga-data"
	}
	return filepath.Join(home, ".local", "share", "beluga")
}

// DefaultConfigDir is where the apps keep their settings: $XDG_CONFIG_HOME/beluga when set, else %APPDATA%\Beluga
// on Windows, ~/Library/Application Support/Beluga on macOS, ~/.config/beluga elsewhere.
func DefaultConfigDir() string {
	if d := os.Getenv("XDG_CONFIG_HOME"); d != "" {
		return filepath.Join(d, "beluga")
	}
	d, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" || runtime.GOOS == "ios" {
		return filepath.Join(d, "Beluga")
	}
	return filepath.Join(d, "beluga")
}

// SocketPath is the local API socket inside a data directory.
func SocketPath(dataDir string) string { return filepath.Join(dataDir, "api.sock") }

// MaxSocketPath is the smallest sun_path among supported systems (BSD/macOS), without the NUL.
const MaxSocketPath = 104
