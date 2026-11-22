package config

import (
	"os"
	"path/filepath"
)

// DefaultDataDir is $XDG_DATA_HOME/beluga, else ~/.local/share/beluga (spec/local-api.md).
func DefaultDataDir() string {
	if d := os.Getenv("XDG_DATA_HOME"); d != "" {
		return filepath.Join(d, "beluga")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "beluga-data"
	}
	return filepath.Join(home, ".local", "share", "beluga")
}

// SocketPath is the local API socket inside a data directory.
func SocketPath(dataDir string) string { return filepath.Join(dataDir, "api.sock") }

// MaxSocketPath is the smallest sun_path among supported systems (BSD/macOS), without the NUL.
const MaxSocketPath = 104
