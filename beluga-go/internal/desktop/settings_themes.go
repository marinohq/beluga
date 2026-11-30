package desktop

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/marinohq/beluga/beluga-go/internal/theme"
)

// Custom themes are files next to desktop.toml: themes/<id>.json in internal/theme's format, one per theme, so a
// damaged one costs nothing but itself. Each is read and checked like a theme from anywhere else. A file that can't be
// used is skipped and never deleted.

// CustomTheme is a custom theme as the page sees it: every role, nothing else a file may hold.
type CustomTheme struct {
	ID    string            `json:"id"`
	Name  string            `json:"name"`
	Dark  bool              `json:"dark"`
	Roles map[string]string `json:"roles"`
}

const (
	maxCustomThemes = 50  // keeps a picker usable and a save small
	maxThemeFiles   = 500 // directory entries looked at, whatever was put into the folder
)

func customOf(t theme.Theme) CustomTheme {
	roles := make(map[string]string, len(theme.RoleNames))
	for _, r := range theme.RoleNames {
		roles[r] = t.Roles.Get(r)
	}
	return CustomTheme{ID: t.ID, Name: t.Name, Dark: t.Dark, Roles: roles}
}

// openThemes opens the themes folder next to desktop.toml. Everything in it goes through os.Root, so no name or link
// leads out of it; a folder that is itself a link out of the settings folder is refused.
func openThemes(settingsPath string, create bool) (*os.Root, error) {
	dir := filepath.Dir(settingsPath)
	if create {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
	}
	parent, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = parent.Close() }()
	if create {
		if err := parent.Mkdir("themes", 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
	}
	return parent.OpenRoot("themes")
}

// loadCustomThemes reads the usable theme files, by name.
func loadCustomThemes(settingsPath string) []theme.Theme {
	root, err := openThemes(settingsPath, false)
	if err != nil {
		return nil
	}
	defer func() { _ = root.Close() }()
	return readThemes(root)
}

func readThemes(root *os.Root) []theme.Theme {
	d, err := root.Open(".")
	if err != nil {
		return nil
	}
	defer func() { _ = d.Close() }()
	entries, err := d.ReadDir(maxThemeFiles)
	if err != nil {
		return nil
	}
	var out []theme.Theme
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		if t, err := loadCustomTheme(root, e); err == nil {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, func(a, b theme.Theme) int {
		return strings.Compare(a.Name+"\x00"+a.ID, b.Name+"\x00"+b.ID)
	})
	return out[:min(len(out), maxCustomThemes)]
}

func loadCustomTheme(root *os.Root, e fs.DirEntry) (theme.Theme, error) {
	fi, err := e.Info()
	if err != nil {
		return theme.Theme{}, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > theme.MaxSize {
		return theme.Theme{}, errors.New("not a theme file")
	}
	f, err := root.Open(e.Name())
	if err != nil {
		return theme.Theme{}, err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, theme.MaxSize+1)) // it may have grown since
	if err != nil {
		return theme.Theme{}, err
	}
	t, err := theme.Parse(b)
	if err == nil && e.Name() != t.ID+".json" {
		err = errors.New("the file name is not the theme's ID")
	}
	return t, err
}

// saveTheme writes one theme of one's own, new or changed.
func saveTheme(settingsPath string, c CustomTheme) error {
	t, err := theme.New(c.ID, c.Name, c.Dark, c.Roles)
	if err != nil {
		return err
	}
	root, err := openThemes(settingsPath, true)
	if err != nil {
		return fmt.Errorf("save theme: %w", err)
	}
	defer func() { _ = root.Close() }()
	old := readThemes(root)
	if len(old) >= maxCustomThemes && !slices.ContainsFunc(old, func(x theme.Theme) bool { return x.ID == t.ID }) {
		return fmt.Errorf("you have %d themes of your own; delete one first", maxCustomThemes)
	}
	if err := writeTheme(root, t); err != nil {
		return fmt.Errorf("save theme: %w", err)
	}
	return nil
}

// deleteTheme deletes one theme of one's own.
func deleteTheme(settingsPath, id string) error {
	if _, ok := theme.Lookup(id); ok || !theme.ValidID(id) {
		return fmt.Errorf("theme: %q is not a theme of your own", id)
	}
	root, err := openThemes(settingsPath, false)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("delete theme: %w", err)
	}
	defer func() { _ = root.Close() }()
	if err := root.Remove(id + ".json"); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("delete theme: %w", err)
	}
	return nil
}

func writeTheme(root *os.Root, t theme.Theme) error {
	b, err := t.JSON()
	if err != nil {
		return err
	}
	name := t.ID + ".json"                                                 // a checked ID: letters, digits and dashes
	tmp := fmt.Sprintf("%s.%s.tmp", name, rand.Text())                     // its own name, so two saves never share one
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // never through a link
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err = errors.Join(err, f.Close()); err == nil {
		err = root.Rename(tmp, name)
	}
	if err != nil {
		_ = root.Remove(tmp)
	}
	return err
}
