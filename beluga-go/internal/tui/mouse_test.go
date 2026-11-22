package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func loaded(t *testing.T, f *fakeNode, cfg string) Model {
	t.Helper()
	m := New(f, nil, Options{Theme: builtin[len(builtin)-1], ConfigPath: cfg})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 32})
	return drive(t, next.(Model), tea.Batch(loadInfo(f), loadContacts(f)))
}

// at finds where a clickable layer is drawn, so tests click real screen coordinates.
func at(t *testing.T, m Model, id string) (int, int) {
	t.Helper()
	l := m.scene().GetLayer(id)
	if l == nil {
		t.Fatalf("no clickable %q on screen", id)
	}
	return l.GetX() + 1, l.GetY()
}

func clickOn(t *testing.T, m Model, id string) Model {
	t.Helper()
	x, y := at(t, m, id)
	next, cmd := m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	return drive(t, next.(Model), cmd)
}

func TestMouseContactsSendAndHover(t *testing.T) {
	t.Parallel()
	f := &fakeNode{}
	m := loaded(t, f, "")
	m = clickOn(t, m, "contact:1")
	if m.sel != 1 || m.focus != focusComposer {
		t.Fatalf("click on bob: sel=%d focus=%v", m.sel, m.focus)
	}
	m = clickOn(t, m, "contact:0")
	m.ta.SetValue("clicked send")
	m = clickOn(t, m, "send")
	if len(f.sent) != 1 || f.sent[0] != "clicked send" {
		t.Fatalf("Send button: %v", f.sent)
	}
	x, y := at(t, m, "send")
	next, _ := m.Update(tea.MouseMotionMsg{X: x, Y: y})
	if next.(Model).hover != "send" {
		t.Fatalf("hover = %q", next.(Model).hover)
	}
}

func TestSettingsPreviewCancelSave(t *testing.T) {
	t.Parallel()
	cfg := filepath.Join(t.TempDir(), "beluga", "tui.toml")
	f := &fakeNode{}
	m := loaded(t, f, cfg)
	m = clickOn(t, m, "menu:settings")
	if _, ok := m.ov.(*settingsOverlay); !ok {
		t.Fatalf("settings did not open: %T", m.ov)
	}
	m = clickOn(t, m, "theme:mono") // visible row; then try one further down with the keyboard
	m.ov.key(&m, tea.KeyPressMsg{Code: tea.KeyUp})
	if m.theme.Name == "mono" {
		t.Fatal("arrow did not preview another theme")
	}
	m = clickOn(t, m, "ov:cancel")
	if m.theme.Name != "mono" || m.ov != nil {
		t.Fatalf("cancel: theme %q, overlay %T", m.theme.Name, m.ov)
	}
	m = clickOn(t, m, "menu:settings")
	m = clickOn(t, m, "set:clock")
	m.ov.key(&m, tea.KeyPressMsg{Code: tea.KeyUp})
	picked := m.theme.Name
	m = clickOn(t, m, "ov:save")
	b, err := os.ReadFile(cfg) //nolint:gosec // the test's own temp dir
	if err != nil || !strings.Contains(string(b), `theme = "`+picked+`"`) || !strings.Contains(string(b), `clock = "12h"`) {
		t.Fatalf("saved %q (%v), want theme %s and 12h", b, err, picked)
	}
	if fi, _ := os.Stat(cfg); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 { // Windows: the folder's ACL
		t.Fatalf("tui.toml mode %v", fi.Mode().Perm())
	}
	c, err := LoadConfig(cfg)
	if err != nil || c.Theme != picked || c.Clock != "12h" {
		t.Fatalf("reload: %+v %v", c, err)
	}
}

func TestInviteAndAddDialogs(t *testing.T) {
	t.Parallel()
	f := &fakeNode{}
	m := loaded(t, f, "")
	m = clickOn(t, m, "menu:invite")
	if !strings.Contains(m.View().Content, "TESTLINK") {
		t.Fatal("invite link not shown")
	}
	x, y := at(t, m, "ov:copy")
	next, cmd := m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	m = next.(Model)
	if cmd == nil || len(m.toasts) == 0 || !strings.Contains(m.toasts[0].text, "copied") {
		t.Fatalf("copy: cmd %v toasts %+v", cmd, m.toasts)
	}
	m = clickOn(t, m, "ov:close")
	m = clickOn(t, m, "menu:add")
	next, _ = m.Update(tea.PasteMsg{Content: "beluga://invite/FROMCAROL"})
	m = clickOn(t, next.(Model), "ov:add")
	if len(f.added) != 1 || f.added[0] != "beluga://invite/FROMCAROL" || m.ov != nil || !strings.Contains(m.toasts[0].text, "carol") {
		t.Fatalf("add: %v, overlay %T, toasts %+v", f.added, m.ov, m.toasts)
	}
}

func TestFunctionKeysOpenTheSameDialogs(t *testing.T) {
	t.Parallel()
	m := loaded(t, &fakeNode{}, "")
	for key, want := range map[rune]string{tea.KeyF1: "tui.helpOverlay", tea.KeyF2: "*tui.inviteOverlay", tea.KeyF3: "*tui.addOverlay", tea.KeyF4: "*tui.settingsOverlay"} {
		next, _ := m.Update(tea.KeyPressMsg{Code: key})
		if got := fmt.Sprintf("%T", next.(Model).ov); got != want {
			t.Errorf("key %v opened %s, want %s", key, got, want)
		}
	}
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyF1})
	next, _ = next.(Model).Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if next.(Model).ov != nil {
		t.Fatal("esc did not close help")
	}
}
