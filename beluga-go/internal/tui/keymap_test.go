package tui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestKeymapValidation(t *testing.T) {
	t.Parallel()
	for _, name := range KeymapNames() {
		if _, err := NewKeymap(name, nil); err != nil {
			t.Errorf("preset %s: %v", name, err)
		}
	}
	for over, want := range map[string]string{
		`{"send":["q"],"quit":["q"]}`: "",          // different contexts: fine
		`{"up":["x"],"down":["x"]}`:   "both",      // same context: conflict
		`{"send":["f2"]}`:             "fixed",     // menu keys can't move
		`{"fly":["x"]}`:               "no action", // typo
	} {
		var keys map[string][]string
		_ = jsonUnmarshal(over, &keys)
		_, err := NewKeymap("default", keys)
		switch {
		case want == "" && err != nil:
			t.Errorf("%s: %v", over, err)
		case want != "" && (err == nil || !strings.Contains(err.Error(), want)):
			t.Errorf("%s: err %v, want %q", over, err, want)
		}
	}
	if _, err := NewKeymap("nano", nil); err == nil {
		t.Error("unknown preset accepted")
	}
}

func press(t *testing.T, m Model, key tea.KeyPressMsg) Model {
	t.Helper()
	next, cmd := m.Update(key)
	return drive(t, next.(Model), cmd)
}

func TestVimAndEmacsPresets(t *testing.T) {
	t.Parallel()
	f := &fakeNode{}
	vim, _ := NewKeymap("vim", nil)
	m := New(f, nil, Options{Theme: builtin[len(builtin)-1], Keymap: vim})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 32})
	m = drive(t, next.(Model), tea.Batch(loadInfo(f), loadContacts(f)))
	m = press(t, m, tea.KeyPressMsg{Code: tea.KeyEscape}) // back to the list ("normal mode")
	m = press(t, m, tea.KeyPressMsg{Code: 'G', Text: "G"})
	if m.sel != 1 || m.focus != focusContacts {
		t.Fatalf("vim G: sel %d focus %v", m.sel, m.focus)
	}
	m = press(t, m, tea.KeyPressMsg{Code: 'g', Text: "g"})
	m = press(t, m, tea.KeyPressMsg{Code: 'i', Text: "i"})
	if m.sel != 0 || m.focus != focusComposer {
		t.Fatalf("vim g then i: sel %d focus %v", m.sel, m.focus)
	}
	m = press(t, m, tea.KeyPressMsg{Code: ':', Text: ":"}) // text in the message box, never the palette
	if m.ov != nil || m.ta.Value() != ":" {
		t.Fatalf("':' in the composer: overlay %T value %q", m.ov, m.ta.Value())
	}

	emacs, _ := NewKeymap("emacs", nil)
	e := New(f, nil, Options{Theme: builtin[len(builtin)-1], Keymap: emacs})
	next, _ = e.Update(tea.WindowSizeMsg{Width: 110, Height: 32})
	e = drive(t, next.(Model), tea.Batch(loadInfo(f), loadContacts(f)))
	e = press(t, e, tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl}) // C-g: back
	e = press(t, e, tea.KeyPressMsg{Code: 'n', Mod: tea.ModCtrl})
	if e.sel != 1 {
		t.Fatalf("emacs C-n: sel %d", e.sel)
	}
	e = press(t, e, tea.KeyPressMsg{Code: 'x', Mod: tea.ModAlt})
	if _, ok := e.ov.(*paletteOverlay); !ok {
		t.Fatalf("emacs M-x: %T", e.ov)
	}
}

func TestRebindSend(t *testing.T) {
	t.Parallel()
	f := &fakeNode{}
	km, err := NewKeymap("default", map[string][]string{"send": {"ctrl+s"}})
	if err != nil {
		t.Fatal(err)
	}
	m := New(f, nil, Options{Theme: builtin[len(builtin)-1], Keymap: km})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 32})
	m = drive(t, next.(Model), tea.Batch(loadInfo(f), loadContacts(f)))
	m.ta.SetValue("hi")
	m = press(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(f.sent) != 0 {
		t.Fatal("enter still sends after rebinding send")
	}
	m = press(t, m, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if len(f.sent) != 1 {
		t.Fatalf("ctrl+s did not send: %v", f.sent)
	}
	if !strings.Contains(strings.Join(m.km.helpLines(), "\n"), "ctrl+s") {
		t.Fatal("help does not show the rebinding")
	}
}

func TestHiddenSidebarAndSettingsSave(t *testing.T) {
	t.Parallel()
	cfg := filepath.Join(t.TempDir(), "tui.toml")
	m := loaded(t, &fakeNode{}, cfg)
	m = clickOn(t, m, "menu:settings")
	m = clickOn(t, m, "set:keymap") // default → vim
	m = clickOn(t, m, "set:sidebar")
	m = clickOn(t, m, "set:sidebar") // normal → narrow → hidden
	m = clickOn(t, m, "ov:save")
	if m.sidebarWidth() != 0 || m.scene().GetLayer("contact:0") != nil || m.vp.Width() < 100 {
		t.Fatalf("hidden sidebar: width %d, vp %d", m.sidebarWidth(), m.vp.Width())
	}
	b, _ := os.ReadFile(cfg) //nolint:gosec // test temp dir
	if !strings.Contains(string(b), `keymap = "vim"`) || !strings.Contains(string(b), `sidebar = "hidden"`) {
		t.Fatalf("saved: %s", b)
	}
	if c, err := LoadConfig(cfg); err != nil || c.Keymap != "vim" {
		t.Fatalf("reload: %+v %v", c, err)
	}
}

func jsonUnmarshal(s string, v any) error { return json.Unmarshal([]byte(s), v) }
