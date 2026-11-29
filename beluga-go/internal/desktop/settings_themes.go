package desktop

import (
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

func themesDir(settingsPath string) string {
	return filepath.Join(filepath.Dir(settingsPath), "themes")
}

// loadCustomThemes reads the usable theme files, by name. Everything goes through os.Root: no name or link in the
// folder leads out of it.
func loadCustomThemes(dir string) []theme.Theme {
	root, err := os.OpenRoot(dir)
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

// checkCustomThemes turns what the page sent into themes, or says what is wrong with the first bad one.
func checkCustomThemes(list []CustomTheme) ([]theme.Theme, error) {
	if len(list) > maxCustomThemes {
		return nil, fmt.Errorf("at most %d themes of your own", maxCustomThemes)
	}
	var out []theme.Theme
	for _, c := range list {
		t, err := theme.New(c.ID, c.Name, c.Dark, c.Roles)
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(out, func(x theme.Theme) bool { return x.ID == t.ID }) {
			return nil, fmt.Errorf("theme: %q comes twice", t.ID)
		}
		out = append(out, t)
	}
	return out, nil
}

// saveCustomThemes makes the folder hold these themes: new and changed ones are written through a temporary file,
// readable ones no longer in the list are deleted.
func saveCustomThemes(dir string, list []theme.Theme) error {
	if len(list) > 0 {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("save theme: %w", err)
		}
	}
	root, err := os.OpenRoot(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil // nothing to save, nothing to delete
	}
	if err != nil {
		return fmt.Errorf("save theme: %w", err)
	}
	defer func() { _ = root.Close() }()
	old := readThemes(root)
	for _, t := range list {
		if slices.Contains(old, t) {
			continue
		}
		if err := writeTheme(root, t); err != nil {
			return fmt.Errorf("save theme: %w", err)
		}
	}
	for _, t := range old {
		if !slices.ContainsFunc(list, func(x theme.Theme) bool { return x.ID == t.ID }) {
			if err := root.Remove(t.ID + ".json"); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf("delete theme: %w", err)
			}
		}
	}
	return nil
}

func writeTheme(root *os.Root, t theme.Theme) error {
	b, err := t.JSON()
	if err != nil {
		return err
	}
	name := t.ID + ".json" // a checked ID: letters, digits and dashes
	tmp := name + ".tmp"
	if err := root.Remove(tmp); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // never through a link
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return root.Rename(tmp, name)
}
