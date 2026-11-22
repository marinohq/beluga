package config

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDefaultDirs(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "/x/data")
	t.Setenv("XDG_CONFIG_HOME", "/x/config")
	if got := DefaultDataDir(); got != filepath.Join("/x/data", "beluga") {
		t.Errorf("XDG_DATA_HOME override: %q", got)
	}
	if got := DefaultConfigDir(); got != filepath.Join("/x/config", "beluga") {
		t.Errorf("XDG_CONFIG_HOME override: %q", got)
	}
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	want := map[string]string{"linux": ".local/share/beluga", "darwin": "Library/Application Support/Beluga", "windows": `Beluga`}
	if w, ok := want[runtime.GOOS]; ok && !strings.HasSuffix(filepath.ToSlash(DefaultDataDir()), filepath.ToSlash(w)) {
		t.Errorf("data dir on %s: %q, want …%s", runtime.GOOS, DefaultDataDir(), w)
	}
	if len(SocketPath(DefaultDataDir())) > MaxSocketPath {
		t.Errorf("default socket path too long: %q", SocketPath(DefaultDataDir()))
	}
}
