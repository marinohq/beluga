package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/marinohq/beluga/beluga-go/internal/theme"
)

func ownTheme(t *testing.T, id, name, from string) CustomTheme {
	t.Helper()
	b, ok := theme.Lookup(from)
	if !ok {
		t.Fatal(from)
	}
	c := customOf(b)
	c.ID, c.Name = id, name
	return c
}

func TestCustomThemesRoundTrip(t *testing.T) {
	dir := t.TempDir()
	svc := &Service{SettingsPath: filepath.Join(dir, "desktop.toml")}
	if got := svc.Settings().Custom; len(got) != 0 {
		t.Fatalf("fresh: %+v", got)
	}
	sea, ink := ownTheme(t, "mine-1", "Sea", "nord"), ownTheme(t, "mine-2", "Ink", "gruvbox-light")
	st, err := svc.SaveSettings(Settings{DarkTheme: "mine-1", LightTheme: "mine-2", Custom: []CustomTheme{sea, ink}})
	if err != nil || st.DarkTheme != "mine-1" || st.LightTheme != "mine-2" {
		t.Fatalf("%+v %v", st, err)
	}
	got := svc.Settings()
	if got.DarkTheme != "mine-1" || got.LightTheme != "mine-2" || len(got.Custom) != 2 || got.Custom[0].Name != "Ink" ||
		got.Custom[1].Roles["bg"] != sea.Roles["bg"] {
		t.Fatalf("%+v", got)
	}
	if fi, err := os.Stat(filepath.Join(dir, "themes", "mine-1.json")); err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600) {
		t.Fatalf("%v %v", fi, err)
	}
	// A save that doesn't mention custom themes leaves them alone.
	if st, err = svc.SaveSettings(Settings{DarkTheme: "mine-1"}); err != nil || len(st.Custom) != 2 || st.DarkTheme != "mine-1" {
		t.Fatalf("%+v %v", st, err)
	}
	// Renamed and one deleted; the deleted one was selected.
	sea.Name = "Deep sea"
	st, err = svc.SaveSettings(Settings{DarkTheme: "mine-1", LightTheme: "mine-2", Custom: []CustomTheme{sea}})
	if err != nil || st.LightTheme != "beluga-light" || st.DarkTheme != "mine-1" {
		t.Fatalf("%+v %v", st, err)
	}
	if got = svc.Settings(); len(got.Custom) != 1 || got.Custom[0].Name != "Deep sea" {
		t.Fatalf("%+v", got)
	}
	if st, err = svc.SaveSettings(Settings{Custom: []CustomTheme{}}); err != nil || len(st.Custom) != 0 || len(svc.Settings().Custom) != 0 {
		t.Fatalf("%+v %v", st, err)
	}
}

func TestCustomThemesNeverTrusted(t *testing.T) {
	dir := t.TempDir()
	svc := &Service{SettingsPath: filepath.Join(dir, "desktop.toml")}
	good := ownTheme(t, "mine-1", "Sea", "nord")
	if _, err := svc.SaveSettings(Settings{DarkTheme: "mine-1", Custom: []CustomTheme{good}}); err != nil {
		t.Fatal(err)
	}
	bad := func(change func(*CustomTheme)) CustomTheme {
		c := ownTheme(t, "mine-2", "Other", "nord")
		change(&c)
		return c
	}
	for name, c := range map[string]CustomTheme{
		"built-in ID":  bad(func(c *CustomTheme) { c.ID = "nord" }),
		"path":         bad(func(c *CustomTheme) { c.ID = "../evil" }),
		"no name":      bad(func(c *CustomTheme) { c.Name = " " }),
		"css":          bad(func(c *CustomTheme) { c.Roles["bg"] = "url(https://x)" }),
		"unknown role": bad(func(c *CustomTheme) { c.Roles["sparkle"] = "#000000" }),
		"missing role": bad(func(c *CustomTheme) { delete(c.Roles, "text") }),
		"unreadable":   bad(func(c *CustomTheme) { c.Roles["text"] = c.Roles["bg"] }),
		"twice":        good,
	} {
		if _, err := svc.SaveSettings(Settings{Theme: "dark", Custom: []CustomTheme{good, c}}); err == nil {
			t.Errorf("%s: saved", name)
		}
	}
	// A refused save changed nothing.
	if got := svc.Settings(); len(got.Custom) != 1 || got.Theme != "system" || got.DarkTheme != "mine-1" {
		t.Fatalf("%+v", got)
	}

	// Damaged files are skipped, and stay where they are for the user to look at.
	themes := filepath.Join(dir, "themes")
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	raw, err := root.ReadFile("themes/mine-1.json")
	if err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		if err := root.WriteFile("themes/"+name, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("broken.json", "{")
	write("huge.json", strings.Repeat(" ", theme.MaxSize+1))
	write("other-name.json", string(raw)) // the ID inside is mine-1
	write("nord.json", strings.Replace(string(raw), `"mine-1"`, `"nord"`, 1))
	write("mine-9.json", strings.Replace(strings.Replace(string(raw), `"mine-1"`, `"mine-9"`, 1), `"bg": "`, `"bg": "url`, 1))
	if err := os.Mkdir(filepath.Join(themes, "mine-8.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		outside := filepath.Join(dir, "outside.json")
		if err := root.WriteFile("outside.json", []byte(strings.Replace(string(raw), `"mine-1"`, `"mine-7"`, 1)), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(themes, "mine-7.json")); err != nil {
			t.Fatal(err)
		}
	}
	if got := svc.Settings().Custom; len(got) != 1 || got[0].ID != "mine-1" {
		t.Fatalf("%+v", got)
	}
	// Saving over a planted link writes the theme, not the link's target.
	if runtime.GOOS != "windows" {
		victim := filepath.Join(dir, "victim")
		if err := root.WriteFile("victim", []byte("keep"), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"mine-5.json", "mine-5.json.tmp"} {
			if err := os.Symlink(victim, filepath.Join(themes, name)); err != nil {
				t.Fatal(err)
			}
		}
		five := ownTheme(t, "mine-5", "Five", "nord")
		if st, err := svc.SaveSettings(Settings{DarkTheme: "mine-1", Custom: []CustomTheme{good, five}}); err != nil || len(st.Custom) != 2 {
			t.Fatalf("%+v %v", st, err)
		}
		if b, err := root.ReadFile("victim"); err != nil || string(b) != "keep" {
			t.Fatalf("the save followed a link: %q %v", b, err)
		}
		if got := svc.Settings().Custom; len(got) != 2 {
			t.Fatalf("%+v", got)
		}
		if _, err := svc.SaveSettings(Settings{DarkTheme: "mine-1", Custom: []CustomTheme{good}}); err != nil {
			t.Fatal(err)
		}
	}
	// Caps: too many themes are refused in a save and cut off on load.
	many := make([]CustomTheme, maxCustomThemes+1)
	for i := range many {
		many[i] = ownTheme(t, fmt.Sprintf("many-%d", i), "Many", "nord")
	}
	if _, err := svc.SaveSettings(Settings{Custom: many}); err == nil {
		t.Fatal("saved too many themes")
	}
	for _, c := range many {
		write(c.ID+".json", strings.Replace(string(raw), `"mine-1"`, `"`+c.ID+`"`, 1))
	}
	if got := svc.Settings().Custom; len(got) != maxCustomThemes {
		t.Fatalf("%d themes loaded", len(got))
	}
	for _, c := range many {
		if err := os.Remove(filepath.Join(themes, c.ID+".json")); err != nil {
			t.Fatal(err)
		}
	}
	// The selected theme's file is damaged: Beluga's colours, and the other settings stay.
	write("mine-1.json", "not json")
	if got := svc.Settings(); got.DarkTheme != "beluga-dark" || len(got.Custom) != 0 {
		t.Fatalf("%+v", got)
	}
	if _, err := svc.SaveSettings(Settings{Custom: []CustomTheme{}}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(themes, "broken.json")); err != nil {
		t.Fatal("a file Beluga couldn't read was deleted")
	}
	if _, err := (&Service{}).SaveSettings(Settings{Custom: []CustomTheme{good}, DarkTheme: "mine-1"}); err != nil {
		t.Fatal("in-memory save:", err)
	}
}
