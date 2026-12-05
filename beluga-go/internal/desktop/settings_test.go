package desktop

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/marinohq/beluga/beluga-go/internal/client"
)

// settingsNode answers the G4 methods.
type settingsNode struct {
	got    map[string]map[string]any
	nearby bool
}

func (f *settingsNode) Call(method string, params, out any) error {
	if f.got == nil {
		f.got = map[string]map[string]any{}
	}
	p, _ := params.(map[string]any)
	f.got[method] = p
	switch method {
	case "profile.set":
	case "node.info":
		*out.(*Info) = Info{Name: "Ana\u202e", Short: alice}
	case "contact.rename":
		*out.(*client.Contact) = client.Contact{Short: alice, Name: p["name"].(string) + "\x07"}
	case "nearby.get":
		*out.(*Nearby) = Nearby{On: f.nearby, Available: true}
	case "nearby.set":
		f.nearby = p["on"].(bool)
		*out.(*Nearby) = Nearby{On: f.nearby, Available: true}
	default:
		return errors.New("unexpected " + method)
	}
	return nil
}

func TestSettingsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cfg", "desktop.toml")
	svc := &Service{SettingsPath: path}
	if got := svc.Settings(); got.Theme != "system" || got.Accent != "blue" || got.TextSize != "normal" || got.Onboarded {
		t.Fatalf("defaults: %+v", got)
	}
	saved, err := svc.SaveSettings(Settings{Theme: "dark", Accent: "nope", TextSize: "large", Onboarded: true, BackupNudged: true})
	if err != nil {
		t.Fatal(err)
	}
	if saved.Accent != "blue" {
		t.Fatalf("unknown accent kept: %+v", saved)
	}
	got := svc.Settings()
	if got.Theme != "dark" || got.TextSize != "large" || !got.Onboarded || !got.BackupNudged || got.Version != SettingsVersion {
		t.Fatalf("reloaded: %+v", got)
	}
	if fi, err := os.Stat(path); err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600) {
		t.Fatalf("mode: %v %v", fi, err)
	}
	if err := os.WriteFile(path, []byte("theme = [broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := svc.Settings(); got.Theme != "system" {
		t.Fatalf("broken file: %+v", got)
	}
	if _, err := (&Service{}).SaveSettings(Settings{Theme: "light"}); err != nil {
		t.Fatal("in-memory save:", err)
	}
}

func TestSettingsThemes(t *testing.T) {
	svc := &Service{SettingsPath: filepath.Join(t.TempDir(), "desktop.toml")}
	if got := svc.Settings(); got.LightTheme != "beluga-light" || got.DarkTheme != "beluga-dark" || got.ReduceMotion {
		t.Fatalf("defaults: %+v", got)
	}
	for _, c := range []struct{ name, light, dark, wantLight, wantDark string }{
		{"both known", "catppuccin-latte", "nord", "catppuccin-latte", "nord"},
		{"wrong brightness", "nord", "catppuccin-latte", "beluga-light", "beluga-dark"},
		{"not an ID", "", "../x", "beluga-light", "beluga-dark"},
		{"not here now", "mine-1", "mine-2", "mine-1", "mine-2"}, // its file may come back
	} {
		if _, err := svc.SaveSettings(Settings{LightTheme: c.light, DarkTheme: c.dark, ReduceMotion: true}); err != nil {
			t.Fatal(err)
		}
		got := svc.Settings()
		if got.LightTheme != c.wantLight || got.DarkTheme != c.wantDark || !got.ReduceMotion {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}

func TestSettingsChatLook(t *testing.T) {
	svc := &Service{SettingsPath: filepath.Join(t.TempDir(), "desktop.toml")}
	if got := svc.Settings(); got.Wallpaper != "bubbles" || got.Bubbles != "round" {
		t.Fatalf("defaults: %+v", got)
	}
	if _, err := svc.SaveSettings(Settings{Wallpaper: "depths", Bubbles: "square"}); err != nil {
		t.Fatal(err)
	}
	if got := svc.Settings(); got.Wallpaper != "depths" || got.Bubbles != "square" {
		t.Fatalf("saved: %+v", got)
	}
	if got, _ := svc.SaveSettings(Settings{Wallpaper: "../x.svg", Bubbles: "spiky"}); got.Wallpaper != "bubbles" || got.Bubbles != "round" {
		t.Fatalf("unknown kept: %+v", got)
	}
	// Someone who turned it off keeps it off, whatever else is saved later.
	if _, err := svc.SaveSettings(Settings{Wallpaper: "none"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := svc.SaveSettings(Settings{Bubbles: "soft", Set: []string{"bubbles"}}); got.Wallpaper != "none" || got.Bubbles != "soft" {
		t.Fatalf("none not kept: %+v", got)
	}
	// Every wallpaper the settings allow is a brand file, and the other way round.
	files, err := filepath.Glob("../../../assets/brand/wallpapers/*.svg")
	if err != nil || len(files) != len(wallpapers)-1 {
		t.Fatalf("%d wallpapers allowed, %d files (%v)", len(wallpapers)-1, len(files), err)
	}
	for _, f := range files {
		if name := strings.TrimSuffix(filepath.Base(f), ".svg"); !slices.Contains(wallpapers, name) {
			t.Errorf("%s is not allowed in the settings", name)
		}
	}
}

func TestNameRenameNearby(t *testing.T) {
	f := &settingsNode{}
	svc := &Service{API: f}
	info, err := svc.SetName("  Ana ")
	if err != nil || f.got["profile.set"]["name"] != "Ana" || strings.ContainsRune(info.Name, '\u202e') {
		t.Fatalf("set name: %+v %v %v", info, f.got["profile.set"], err)
	}
	if _, err := svc.SetName("bad\x1bname"); err == nil {
		t.Fatal("control character accepted")
	}
	c, err := svc.RenameContact(alice, " Grandma ")
	if err != nil || f.got["contact.rename"]["name"] != "Grandma" || strings.ContainsRune(c.Name, '\a') {
		t.Fatalf("rename: %+v %v", c, err)
	}
	for _, bad := range [][2]string{{"zz", "x"}, {alice, "  "}} {
		if _, err := svc.RenameContact(bad[0], bad[1]); err == nil {
			t.Fatalf("rename %q accepted", bad)
		}
	}
	if n, err := svc.SetNearby(true); err != nil || !n.On {
		t.Fatalf("nearby: %+v %v", n, err)
	}
	if n, err := svc.Nearby(); err != nil || !n.On || !n.Available {
		t.Fatalf("nearby get: %+v %v", n, err)
	}
}

// Each setting the page can name in "set" is saved alone: it changes, and nothing else does.
func TestEverySettingCanBeSetAlone(t *testing.T) {
	want := Settings{
		Theme: "dark", LightTheme: "catppuccin-latte", DarkTheme: "nord", Accent: "deep", ReduceMotion: true, Wallpaper: "waves",
		Bubbles: "soft", TextSize: "large", Compact: true, Onboarded: true, BackupNudged: true, RecoveryPending: true,
		UpdatesOff: true, UpdateDismissed: "0.1.0-alpha.7",
	}
	fresh := Settings{}.normalize()
	typ := reflect.TypeFor[Settings]()
	n := 0
	for i := range typ.NumField() {
		key := typ.Field(i).Tag.Get("toml")
		if key == "-" || key == "version" {
			continue
		}
		n++
		svc := &Service{SettingsPath: filepath.Join(t.TempDir(), "desktop.toml")}
		ask := want
		ask.Set = []string{typ.Field(i).Tag.Get("json")}
		if _, err := svc.SaveSettings(ask); err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		expect := fresh
		reflect.ValueOf(&expect).Elem().Field(i).Set(reflect.ValueOf(want).Field(i))
		if got := svc.Settings(); !reflect.DeepEqual(got, expect) {
			t.Errorf("%s: %+v, want %+v", key, got, expect)
		}
	}
	if n != 14 {
		t.Fatalf("%d settings tested", n)
	}
}

// What the window shows names no folder and no system call; the cause stays for whoever debugs it.
func TestSettingsErrorsArePlain(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "conf", "desktop.toml")
	s := &Service{SettingsPath: path}
	file := filepath.Join(dir, "conf")
	check := func(what string, st Settings) {
		t.Helper()
		_, err := s.SaveSettings(st)
		if err == nil {
			t.Fatalf("%s: saved", what)
		}
		if got := err.Error(); strings.Contains(got, dir) || strings.Contains(got, "desktop.toml") || strings.Contains(got, "themes") || !strings.HasPrefix(got, "Your settings couldn't be saved: ") {
			t.Errorf("%s: %q", what, got)
		}
	}
	own := ownTheme(t, "mine-1", "Mine", "nord")
	theme1 := Settings{Set: []string{}, SaveTheme: &own}

	if err := os.WriteFile(file, nil, 0o600); err != nil { // a file where the folder belongs
		t.Fatal(err)
	}
	check("no folder", Settings{})
	check("no folder, a theme", theme1)
	if err := errors.Join(os.Remove(file), os.MkdirAll(path, 0o700)); err != nil { // a folder where the file belongs
		t.Fatal(err)
	}
	check("a folder", Settings{})
	if err := errors.Join(os.Remove(path), os.Symlink(t.TempDir(), filepath.Join(file, "themes"))); err != nil {
		t.Fatal(err)
	}
	check("themes elsewhere", theme1)

	for cause, want := range map[error]string{
		syscall.ENOSPC: "the disk is full", syscall.EDQUOT: "the disk is full",
		syscall.EROFS: "doesn't let Beluga change", syscall.EACCES: "doesn't let Beluga change", syscall.EIO: "can't use its settings folder",
	} {
		for _, e := range []error{&fs.PathError{Op: "open", Path: path, Err: cause}, &os.LinkError{Op: "rename", Old: path, New: path, Err: cause}} {
			got := plainly(fmt.Errorf("save settings: %w", e))
			if !strings.Contains(got.Error(), want) || strings.Contains(got.Error(), dir) || !errors.Is(got, cause) {
				t.Errorf("%v: %q", e, got)
			}
		}
	}
	for _, e := range []error{errNewer, errors.New("you have 50 themes of your own; delete one first")} {
		if plainly(e) != e { //nolint:errorlint // the very same one
			t.Errorf("%v changed", e)
		}
	}
	if plainly(nil) != nil {
		t.Error("an error out of nothing")
	}
}
