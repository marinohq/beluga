package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuiltinThemesReadable(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for _, th := range builtin {
		if seen[th.Name] {
			t.Errorf("duplicate theme %q", th.Name)
		}
		seen[th.Name] = true
		if err := th.validate(); err != nil {
			t.Errorf("%s: %v", th.Name, err)
		}
		for _, w := range th.ContrastWarnings() {
			t.Errorf("%s: %s", th.Name, w)
		}
	}
	for _, want := range []string{"terminal", "mono", "catppuccin-mocha", "catppuccin-latte", "nord", "gruvbox-dark", "dracula", "tokyo-night", "rose-pine", "balu"} {
		if !seen[want] {
			t.Errorf("missing built-in theme %q", want)
		}
	}
}

func TestCustomThemeInheritsAndValidates(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name+".toml"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("mine", "inherit = \"nord\"\naccent = \"#ff9900\"\n")
	th, warns, err := LookupTheme("mine", dir)
	if err != nil || th.Accent != "#ff9900" || th.Base != "#2e3440" || !th.Dark || len(warns) != 0 {
		t.Fatalf("mine: %+v %v %v", th, warns, err)
	}
	write("dim", "base = \"#ffffff\"\ntext = \"#eeeeee\"\n")
	if _, warns, err := LookupTheme("dim", dir); err != nil || len(warns) == 0 || !strings.Contains(warns[0], "text") {
		t.Fatalf("dim: want a contrast warning, got %v %v", warns, err)
	}
	write("bad", "accent = \"blue\"\n")
	if _, _, err := LookupTheme("bad", dir); err == nil {
		t.Fatal("accepted a colour name")
	}
	write("orphan", "inherit = \"nope\"\n")
	if _, _, err := LookupTheme("orphan", dir); err == nil {
		t.Fatal("accepted an unknown parent")
	}
	for _, name := range []string{"../etc/passwd", "", ".hidden", "missing"} {
		if _, _, err := LookupTheme(name, dir); err == nil {
			t.Errorf("LookupTheme(%q) succeeded", name)
		}
	}
}

func TestConfigRejectsUnknownKeysAndNewerVersions(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	p := filepath.Join(dir, "tui.toml")
	if c, err := LoadConfig(p); err != nil || c.Version != ConfigVersion {
		t.Fatalf("missing file: %+v %v", c, err)
	}
	_ = os.WriteFile(p, []byte("version = 1\ntheme = \"nord\"\n"), 0o600)
	if c, err := LoadConfig(p); err != nil || c.Theme != "nord" {
		t.Fatalf("valid: %+v %v", c, err)
	}
	_ = os.WriteFile(p, []byte("thme = \"nord\"\n"), 0o600)
	if _, err := LoadConfig(p); err == nil || !strings.Contains(err.Error(), "thme") {
		t.Fatalf("typo not reported: %v", err)
	}
	_ = os.WriteFile(p, []byte("version = 99\n"), 0o600)
	if _, err := LoadConfig(p); err == nil {
		t.Fatal("newer version accepted")
	}
}
