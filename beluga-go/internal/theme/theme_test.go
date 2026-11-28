package theme

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const brand = "../../../assets/brand"

func TestContrastVectors(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.Join(brand, "contrast-vectors.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Contrast []struct {
			A, B  string
			Ratio float64
			Pass  bool
		}
	}
	if err := json.Unmarshal(b, &v); err != nil || len(v.Contrast) == 0 {
		t.Fatalf("vectors: %v", err)
	}
	for _, c := range v.Contrast {
		got, err := Contrast(c.A, c.B)
		if err != nil {
			t.Fatal(err)
		}
		if math.Abs(got-c.Ratio) > 0.006 || (got >= AA) != c.Pass {
			t.Errorf("Contrast(%s, %s) = %.3f, want %.2f (pass %v)", c.A, c.B, got, c.Ratio, c.Pass)
		}
	}
	if _, err := Contrast("blue", "#ffffff"); err == nil {
		t.Error("accepted a colour name")
	}
}

func TestBuiltinsComplete(t *testing.T) {
	t.Parallel()
	all := Builtins()
	if len(all) < 12 {
		t.Fatalf("only %d built-ins", len(all))
	}
	seen := map[string]bool{}
	for _, th := range all {
		if seen[th.ID] {
			t.Errorf("duplicate %q", th.ID)
		}
		seen[th.ID] = true
		if err := th.Validate(); err != nil {
			t.Errorf("%s: %v", th.ID, err)
		}
		for _, role := range RoleNames {
			if th.Roles.Get(role) == "" {
				t.Errorf("%s: role %s unset", th.ID, role)
			}
		}
		if th.Pair != "" {
			p, ok := Lookup(th.Pair)
			if !ok || p.Dark == th.Dark {
				t.Errorf("%s: pair %q missing or the same brightness", th.ID, th.Pair)
			}
		}
	}
	for _, want := range []string{"beluga-light", "beluga-dark", "catppuccin-latte", "catppuccin-frappe", "catppuccin-macchiato",
		"catppuccin-mocha", "nord", "gruvbox-dark", "gruvbox-light", "dracula", "tokyo-night", "rose-pine"} {
		if !seen[want] {
			t.Errorf("missing built-in %q", want)
		}
	}
	if all[0].ID != "beluga-light" || all[1].ID != "beluga-dark" {
		t.Errorf("Beluga themes must come first, got %s, %s", all[0].ID, all[1].ID)
	}
}

// The embedded copy must be the brand files, byte for byte (go generate ./internal/theme refreshes it).
func TestBuiltinCopyMatchesBrand(t *testing.T) {
	t.Parallel()
	src, err := filepath.Glob(filepath.Join(brand, "themes", "*.json"))
	if err != nil || len(src) == 0 {
		t.Fatalf("no brand themes: %v", err)
	}
	dst, _ := filepath.Glob(filepath.Join("builtin", "*.json"))
	if len(dst) != len(src) {
		t.Fatalf("builtin/ has %d themes, assets/brand/themes %d: run go generate ./internal/theme", len(dst), len(src))
	}
	for _, p := range src {
		a, _ := fs.ReadFile(os.DirFS(filepath.Join(brand, "themes")), filepath.Base(p))
		b, err := files.ReadFile("builtin/" + filepath.Base(p))
		if err != nil || !bytes.Equal(a, b) {
			t.Errorf("%s differs from the brand copy: run go generate ./internal/theme", filepath.Base(p))
		}
	}
}

func TestParseRejects(t *testing.T) {
	t.Parallel()
	good := `{"format":"beluga-theme","version":1,"id":"mine","name":"Mine","group":"mine","inherit":"nord","roles":{"accent":"#b4dbe6"}}`
	th, err := Parse([]byte(good))
	if err != nil {
		t.Fatal(err)
	}
	nord, _ := Lookup("nord")
	if !th.Dark || th.Roles.Bg != nord.Roles.Bg || th.Roles.Accent != "#b4dbe6" || th.Inherit != "nord" {
		t.Fatalf("inherit: %+v", th)
	}
	for name, body := range map[string]string{
		"unknown key":    strings.Replace(good, `"group"`, `"colour":"x","group"`, 1),
		"unknown role":   strings.Replace(good, `"accent"`, `"sparkle":"#000000","accent"`, 1),
		"colour name":    strings.Replace(good, `"#b4dbe6"`, `"blue"`, 1),
		"short hex":      strings.Replace(good, `"#b4dbe6"`, `"#888"`, 1),
		"newer version":  strings.Replace(good, `"version":1`, `"version":2`, 1),
		"wrong format":   strings.Replace(good, `beluga-theme`, `vscode`, 1),
		"bad id":         strings.Replace(good, `"id":"mine"`, `"id":"../x"`, 1),
		"unknown parent": strings.Replace(good, `"nord"`, `"nope"`, 1),
		"no parent":      strings.Replace(good, `"inherit":"nord",`, ``, 1),
		"low contrast":   strings.Replace(good, `"#b4dbe6"`, `"#2f3541"`, 1),
		"trailing data":  good + `{}`,
		"key spelling":   strings.Replace(good, `"accent"`, `"Accent"`, 1),
		"top spelling":   strings.Replace(good, `"name"`, `"Name"`, 1),
		"repeated key":   strings.Replace(good, `"name"`, `"name":"Other","name"`, 1),
		"repeated role":  strings.Replace(good, `"accent"`, `"accent":"#ffffff","accent"`, 1),
		"nested value":   strings.Replace(good, `"name":"Mine"`, `"name":{}`, 1),
		"not an object":  `[]`,
		"built-in ID":    strings.Replace(good, `"id":"mine"`, `"id":"nord"`, 1),
		"bidi in name":   strings.Replace(good, `"Mine"`, `"Mi\u202ene"`, 1),
	} {
		if _, err := Parse([]byte(body)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// The TypeScript reader (lib/themes.ts) has the same cases.
func TestThemeVectors(t *testing.T) {
	t.Parallel()
	b, err := fs.ReadFile(os.DirFS(brand), "theme-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Cases []struct {
			Name  string
			OK    bool
			Theme json.RawMessage
		}
	}
	if err := json.Unmarshal(b, &v); err != nil || len(v.Cases) < 20 {
		t.Fatalf("%d cases, %v", len(v.Cases), err)
	}
	for _, c := range v.Cases {
		th, err := Parse(c.Theme)
		if (err == nil) != c.OK {
			t.Errorf("%s: %v", c.Name, err)
			continue
		}
		if !c.OK {
			continue
		}
		// What is written reads back the same.
		out, err := th.JSON()
		if err != nil {
			t.Errorf("%s: %v", c.Name, err)
		}
		again, err := Parse(out)
		th.Inherit = "" // written complete
		if err != nil || again != th {
			t.Errorf("%s: wrote %s, read %+v (%v)", c.Name, out, again, err)
		}
	}
}

// A custom theme can't pass for one of Beluga's.
func TestParseForcesMine(t *testing.T) {
	t.Parallel()
	th, err := Parse([]byte(`{"format":"beluga-theme","version":1,"id":"x","name":"X","group":"beluga","inherit":"nord","roles":{}}`))
	if err != nil || th.Group != GroupMine {
		t.Fatalf("%+v %v", th, err)
	}
}

func FuzzParse(f *testing.F) {
	f.Add([]byte(`{"format":"beluga-theme","version":1,"id":"x","name":"X","inherit":"nord","roles":{"accent":"#ffffff"}}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		if th, err := Parse(b); err == nil && (th.Validate() != nil || th.Group != GroupMine) {
			t.Fatalf("Parse accepted %+v", th)
		}
	})
}

func TestCheckNamesThePair(t *testing.T) {
	t.Parallel()
	th, _ := Lookup("beluga-light")
	th.Roles.Muted = th.Roles.Bg
	issues := th.Check()
	if len(issues) == 0 || !strings.Contains(issues[0].String(), "muted") {
		t.Fatalf("issues: %v", issues)
	}
	if err := th.Validate(); err == nil || !strings.Contains(err.Error(), "4.5") {
		t.Fatalf("Validate: %v", err)
	}
}
