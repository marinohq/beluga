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

// put saves one theme of one's own, as the page does.
func put(svc *Service, c CustomTheme) (Settings, error) {
	return svc.SaveSettings(Settings{SaveTheme: &c, Set: []string{}})
}

func TestCustomThemesRoundTrip(t *testing.T) {
	dir := t.TempDir()
	svc := &Service{SettingsPath: filepath.Join(dir, "desktop.toml")}
	if got := svc.Settings().Custom; len(got) != 0 {
		t.Fatalf("fresh: %+v", got)
	}
	sea, ink := ownTheme(t, "mine-1", "Sea", "nord"), ownTheme(t, "mine-2", "Inky", "gruvbox-light")
	if _, err := put(svc, ink); err != nil {
		t.Fatal(err)
	}
	st, err := svc.SaveSettings(Settings{SaveTheme: &sea, DarkTheme: "mine-1", LightTheme: "mine-2", Set: []string{"dark_theme", "light_theme"}})
	if err != nil || st.DarkTheme != "mine-1" || st.LightTheme != "mine-2" || st.SaveTheme != nil || st.Set != nil {
		t.Fatalf("%+v %v", st, err)
	}
	got := svc.Settings()
	if got.DarkTheme != "mine-1" || got.LightTheme != "mine-2" || len(got.Custom) != 2 || got.Custom[0].Name != "Inky" ||
		got.Custom[1].Roles["bg"] != sea.Roles["bg"] {
		t.Fatalf("%+v", got)
	}
	if fi, err := os.Stat(filepath.Join(dir, "themes", "mine-1.json")); err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600) {
		t.Fatalf("%v %v", fi, err)
	}
	sea.Name = "Deep sea"
	if st, err = put(svc, sea); err != nil || len(st.Custom) != 2 || st.DarkTheme != "mine-1" {
		t.Fatalf("rename: %+v %v", st, err)
	}
	// Deleting a theme that is in use: its slot goes back to Beluga's, and only it is deleted.
	st, err = svc.SaveSettings(Settings{DeleteTheme: "mine-2", Set: []string{}})
	if err != nil || st.LightTheme != "beluga-light" || st.DarkTheme != "mine-1" || len(st.Custom) != 1 || st.Custom[0].Name != "Deep sea" {
		t.Fatalf("%+v %v", st, err)
	}
	if _, err := svc.SaveSettings(Settings{DeleteTheme: "mine-2", Set: []string{}}); err != nil {
		t.Fatal("deleting twice:", err)
	}
	for _, bad := range []string{"nord", "../desktop", "a/b", ".", "mine-1.json"} {
		if _, err := svc.SaveSettings(Settings{DeleteTheme: bad, Set: []string{}}); err == nil {
			t.Errorf("deleted %q", bad)
		}
	}
	if got := svc.Settings(); len(got.Custom) != 1 {
		t.Fatalf("%+v", got)
	}
}

// QA T8: own themes must survive everything that isn't "delete this theme".
func TestCustomThemesSurviveOtherSaves(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "desktop.toml")
	a, b := &Service{SettingsPath: path}, &Service{SettingsPath: path} // two windows
	stale := a.Settings()
	sea := ownTheme(t, "mine-1", "Sea", "nord")
	if _, err := b.SaveSettings(Settings{SaveTheme: &sea, DarkTheme: "mine-1", Set: []string{"dark_theme"}}); err != nil {
		t.Fatal(err)
	}
	check := func(when string) {
		t.Helper()
		if got := b.Settings(); len(got.Custom) != 1 || got.DarkTheme != "mine-1" {
			t.Fatalf("%s: %+v", when, got)
		}
	}
	stale.Compact, stale.Set = true, []string{"compact"}
	st, err := a.SaveSettings(stale)
	if err != nil || !st.Compact || st.DarkTheme != "mine-1" || len(st.Custom) != 1 {
		t.Fatalf("toggle in a stale window: %+v %v", st, err)
	}
	check("toggle in a stale window")
	for _, custom := range [][]CustomTheme{nil, {}, {ownTheme(t, "mine-9", "Other", "nord")}} {
		if _, err := a.SaveSettings(Settings{Custom: custom, Compact: true, Set: []string{"compact"}}); err != nil {
			t.Fatal(err)
		}
		check("a list in a toggle")
	}
	if _, err := a.SaveSettings(Settings{DarkTheme: "mine-1", Compact: true}); err != nil { // no Set: every value, still no themes
		t.Fatal(err)
	}
	check("a whole save")
	if got := b.Settings(); !got.Compact {
		t.Fatalf("%+v", got)
	}
	// Keys that aren't settings can't be set.
	for _, key := range []string{"custom", "version", "save_theme", "nope"} {
		if _, err := a.SaveSettings(Settings{Set: []string{key}}); err == nil {
			t.Errorf("set %q", key)
		}
	}
	// A theme edited on disk isn't put back by a toggle.
	root, err := os.OpenRoot(filepath.Join(dir, "themes"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	const file = "mine-1.json"
	raw, err := root.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(raw), `"Sea"`, `"Edited"`, 1)
	if err := root.WriteFile(file, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	if st, err := a.SaveSettings(Settings{Compact: false, Set: []string{"compact"}}); err != nil || st.Custom[0].Name != "Edited" {
		t.Fatalf("%+v %v", st, err)
	}
	// A damaged selected theme stays selected, so repairing the file brings it back.
	if err := root.WriteFile(file, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if st, err := a.SaveSettings(Settings{Compact: true, Set: []string{"compact"}}); err != nil || len(st.Custom) != 0 {
		t.Fatalf("%+v %v", st, err)
	}
	if err := root.WriteFile(file, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	check("after repairing the file")
}

func TestSimultaneousSaves(t *testing.T) {
	path := filepath.Join(t.TempDir(), "desktop.toml")
	base := ownTheme(t, "mine-0", "Base", "nord")
	errs := make(chan error, 24)
	for i := range 12 {
		go func() {
			c := base
			c.ID = fmt.Sprintf("mine-%d", i)
			_, err := put(&Service{SettingsPath: path}, c)
			errs <- err
		}()
		go func() {
			_, err := (&Service{SettingsPath: path}).SaveSettings(Settings{Compact: true, Set: []string{"compact"}})
			errs <- err
		}()
	}
	for range 24 {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	if got := (&Service{SettingsPath: path}).Settings(); len(got.Custom) != 12 || !got.Compact {
		t.Fatalf("%d themes, %+v", len(got.Custom), got.Compact)
	}
}

// A settings file that can't be read is never written over.
func TestUnreadableSettingsAreKept(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "desktop.toml")
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	svc := &Service{SettingsPath: path}
	write("version = 99\ntheme = \"dark\"\n")
	if _, err := svc.SaveSettings(Settings{Compact: true, Set: []string{"compact"}}); err == nil || !strings.Contains(err.Error(), "newer") {
		t.Fatalf("newer settings: %v", err)
	}
	// Newer, and with other types than this version knows: still newer, not broken.
	for _, body := range []string{"version = 99\ntheme = { name = \"dark\" }\n", "version = 2\ncompact = \"yes\"\n"} {
		write(body)
		if _, err := svc.SaveSettings(Settings{Compact: true, Set: []string{"compact"}}); err == nil || !strings.Contains(err.Error(), "newer") {
			t.Fatalf("newer settings with other types: %v", err)
		}
		if b, err := os.ReadFile(filepath.Clean(path)); err != nil || string(b) != body {
			t.Fatalf("newer settings were changed: %q %v", b, err)
		}
	}
	write("theme = [broken")
	if _, err := svc.SaveSettings(Settings{Compact: true, Set: []string{"compact"}}); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Clean(path + ".broken")); err != nil || string(b) != "theme = [broken" {
		t.Fatalf("the broken file was not kept: %q %v", b, err)
	}
	if !svc.Settings().Compact {
		t.Fatal("not saved")
	}
	// QA S5: right TOML, wrong types. Saves must work again, and no earlier broken file may be written over.
	for i, body := range []string{"compact = \"yes\"\n", "theme = 1\n", "version = \"one\"\n", "version = -1\ntheme = []\n"} {
		write(body)
		if got := svc.Settings(); got.Theme != "system" || got.Compact {
			t.Fatalf("%q: %+v", body, got)
		}
		if st, err := svc.SaveSettings(Settings{Compact: true, Set: []string{"compact"}}); err != nil || !st.Compact {
			t.Fatalf("%q: %v", body, err)
		}
		if b, err := os.ReadFile(filepath.Clean(fmt.Sprintf("%s.broken-%d", path, i+2))); err != nil || string(b) != body {
			t.Fatalf("%q was not kept: %q %v", body, b, err)
		}
	}
	if b, err := os.ReadFile(filepath.Clean(path + ".broken")); err != nil || string(b) != "theme = [broken" {
		t.Fatalf("the first broken file is gone: %q %v", b, err)
	}
	// What can't be read at all (no permission, a folder) is an error, and stays.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveSettings(Settings{Compact: true, Set: []string{"compact"}}); err == nil {
		t.Fatal("wrote over a folder")
	}
	if fi, err := os.Stat(path); err != nil || !fi.IsDir() {
		t.Fatal("the folder was moved")
	}
}

func TestCustomThemesNeverTrusted(t *testing.T) {
	dir := t.TempDir()
	svc := &Service{SettingsPath: filepath.Join(dir, "desktop.toml")}
	good := ownTheme(t, "mine-1", "Sea", "nord")
	if _, err := svc.SaveSettings(Settings{DarkTheme: "mine-1", SaveTheme: &good, Set: []string{"dark_theme"}}); err != nil {
		t.Fatal(err)
	}
	bad := func(change func(*CustomTheme)) CustomTheme {
		c := ownTheme(t, "mine-2", "Other", "nord")
		change(&c)
		return c
	}
	for name, c := range map[string]CustomTheme{
		"built-in ID":   bad(func(c *CustomTheme) { c.ID = "nord" }),
		"path":          bad(func(c *CustomTheme) { c.ID = "../evil" }),
		"no name":       bad(func(c *CustomTheme) { c.Name = " " }),
		"css":           bad(func(c *CustomTheme) { c.Roles["bg"] = "url(https://x)" }),
		"unknown role":  bad(func(c *CustomTheme) { c.Roles["sparkle"] = "#000000" }),
		"missing role":  bad(func(c *CustomTheme) { delete(c.Roles, "text") }),
		"unreadable":    bad(func(c *CustomTheme) { c.Roles["text"] = c.Roles["bg"] }),
		"device name":   bad(func(c *CustomTheme) { c.ID = "con" }),
		"built-in name": bad(func(c *CustomTheme) { c.Name = "beluga LIGHT" }),
	} {
		if _, err := svc.SaveSettings(Settings{Theme: "dark", SaveTheme: &c, Set: []string{"theme"}}); err == nil {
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
		if st, err := put(svc, five); err != nil || len(st.Custom) != 2 {
			t.Fatalf("%+v %v", st, err)
		}
		if b, err := root.ReadFile("victim"); err != nil || string(b) != "keep" {
			t.Fatalf("the save followed a link: %q %v", b, err)
		}
		if got := svc.Settings().Custom; len(got) != 2 {
			t.Fatalf("%+v", got)
		}
		if _, err := svc.SaveSettings(Settings{DeleteTheme: "mine-5", Set: []string{}}); err != nil {
			t.Fatal(err)
		}
	}
	// Caps: too many themes are refused in a save and cut off on load.
	many := make([]CustomTheme, maxCustomThemes+1)
	for i := range many {
		many[i] = ownTheme(t, fmt.Sprintf("many-%d", i), "Many", "nord")
	}
	for _, c := range many {
		write(c.ID+".json", strings.Replace(string(raw), `"mine-1"`, `"`+c.ID+`"`, 1))
	}
	if got := svc.Settings().Custom; len(got) != maxCustomThemes {
		t.Fatalf("%d themes loaded", len(got))
	}
	if _, err := put(svc, ownTheme(t, "one-more", "One more", "nord")); err == nil {
		t.Fatal("saved too many themes")
	}
	for _, c := range many {
		if err := os.Remove(filepath.Join(themes, c.ID+".json")); err != nil {
			t.Fatal(err)
		}
	}
	// The selected theme's file is damaged: it isn't offered, the other settings stay, and no save deletes a file.
	write("mine-1.json", "not json")
	if got := svc.Settings(); len(got.Custom) != 0 || got.DarkTheme != "mine-1" {
		t.Fatalf("%+v", got)
	}
	if _, err := svc.SaveSettings(Settings{Compact: true, Set: []string{"compact"}}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"broken.json", "mine-1.json", "mine-9.json"} {
		if _, err := os.Stat(filepath.Join(themes, name)); err != nil {
			t.Fatal("a file Beluga couldn't read was deleted:", name)
		}
	}
	if st, err := put(&Service{}, good); err != nil || len(st.Custom) != 1 {
		t.Fatal("in-memory save:", err)
	}
}

// A themes folder that is a link out of the settings folder is not used.
func TestThemesFolderLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need a privilege on Windows")
	}
	dir, outside := t.TempDir(), t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, "themes")); err != nil {
		t.Fatal(err)
	}
	svc := &Service{SettingsPath: filepath.Join(dir, "desktop.toml")}
	if _, err := put(svc, ownTheme(t, "mine-1", "Sea", "nord")); err == nil {
		t.Fatal("wrote through a link")
	}
	if e, err := os.ReadDir(outside); err != nil || len(e) != 0 {
		t.Fatalf("%v %v", e, err)
	}
}
