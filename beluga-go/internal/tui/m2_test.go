package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/marinohq/beluga/beluga-go/internal/discovery/invite"
)

func TestToastsExpireAndDismissOnClick(t *testing.T) {
	t.Parallel()
	m := loaded(t, &fakeNode{}, "")
	m.notify(lvlOK, "first")
	m.notify(lvlErr, "second")
	if len(m.toasts) != 2 || m.toasts[0].text != "second" {
		t.Fatalf("toasts: %+v", m.toasts)
	}
	if !strings.Contains(m.View().Content, "✗ second") || !strings.Contains(m.View().Content, "✓ first") {
		t.Fatal("toast icons/words not drawn")
	}
	next, _ := m.Update(toastExpiredMsg{id: m.toasts[1].id})
	m = next.(Model)
	if len(m.toasts) != 1 || m.toasts[0].text != "second" {
		t.Fatalf("after expiry: %+v", m.toasts)
	}
	m = clickOn(t, m, "toast:"+itoa(m.toasts[0].id))
	if len(m.toasts) != 0 {
		t.Fatal("click did not dismiss the toast")
	}
	for range 5 {
		m.notify(lvlInfo, "x")
	}
	if len(m.toasts) != maxToasts {
		t.Fatalf("%d toasts, want at most %d", len(m.toasts), maxToasts)
	}
}

func TestHeaderButtonsVerifyRemoveSendFile(t *testing.T) {
	t.Parallel()
	f := &fakeNode{}
	m := loaded(t, f, "")
	m = clickOn(t, m, "contact:1") // bob, not verified yet
	m = clickOn(t, m, "chat:verify")
	if !strings.Contains(m.View().Content, "11111  22222") {
		t.Fatal("safety number not shown")
	}
	m = clickOn(t, m, "ov:match")
	if !f.verified || !strings.Contains(m.toasts[0].text, "verified") {
		t.Fatalf("verify: %v %+v", f.verified, m.toasts)
	}
	for range 3 { // a full stack of toasts must not cover a dialog's buttons
		m.notify(lvlInfo, "noise")
	}
	m = clickOn(t, m, "chat:remove")
	m = clickOn(t, m, "ov:remove")
	if len(f.removed) != 1 || f.removed[0] != "bbbb2222" {
		t.Fatalf("remove: %v", f.removed)
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "my photo.jpg")
	if err := os.WriteFile(p, []byte("jpg"), 0o600); err != nil {
		t.Fatal(err)
	}
	m = clickOn(t, m, "chat:file")
	next, _ := m.Update(tea.PasteMsg{Content: "'" + p + "'"}) // what a drag-and-drop pastes
	m = clickOn(t, next.(Model), "ov:send")
	if len(f.files) != 1 || f.files[0] != p {
		t.Fatalf("file.send: %v", f.files)
	}
}

func TestIncomingFileOfferAccept(t *testing.T) {
	t.Parallel()
	f := &fakeNode{}
	m := loaded(t, f, "")
	m.event(eventMsg{"type": "file.offer", "transfer": "t1", "contact": "bbbb2222", "from": "bob", "name": "big.iso", "size": float64(40 << 20)})
	if _, ok := m.ov.(*fileOfferOverlay); !ok || !strings.Contains(m.View().Content, "big.iso") {
		t.Fatalf("offer dialog: %T", m.ov)
	}
	m = clickOn(t, m, "ov:accept")
	if len(f.accepted) != 1 || !f.accepted[0] {
		t.Fatalf("file.accept: %v", f.accepted)
	}
	m.event(eventMsg{"type": "file.progress", "transfer": "t1", "direction": "in", "done": float64(20 << 20), "total": float64(40 << 20)})
	if !strings.Contains(m.View().Content, "big.iso") || !strings.Contains(m.View().Content, "50%") {
		t.Fatal("progress not in the status line")
	}
	cmd := m.event(eventMsg{"type": "file.done", "transfer": "t1", "direction": "in", "name": "big.iso", "path": "/home/x/big.iso"})
	_ = cmd
	if len(m.transfers) != 0 || !strings.Contains(m.toasts[0].text, "Received big.iso") {
		t.Fatalf("done: %v %+v", m.transfers, m.toasts)
	}
}

func TestPaletteSearchesAndRuns(t *testing.T) {
	t.Parallel()
	m := loaded(t, &fakeNode{}, "")
	next, _ := m.Update(tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl})
	m = next.(Model)
	p, ok := m.ov.(*paletteOverlay)
	if !ok {
		t.Fatalf("palette: %T", m.ov)
	}
	for _, r := range "sett" {
		m.ov.key(&m, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	if got := p.shown(); len(got) != 1 || got[0].label != "Settings" {
		t.Fatalf("filter: %v", got)
	}
	m.ov.key(&m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if _, ok := m.ov.(*settingsOverlay); !ok {
		t.Fatalf("enter ran %T", m.ov)
	}
}

func TestDesktopNotificationsOnlyInBackground(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "ghostty")
	t.Setenv("TMUX", "")
	t.Setenv("KITTY_WINDOW_ID", "")
	m := loaded(t, &fakeNode{}, "")
	m.notifyMode = "desktop"
	if m.desktop("t", "b") != nil {
		t.Fatal("desktop notification while the window is focused")
	}
	m.background = true
	if m.desktop("t", "b") == nil {
		t.Fatal("no desktop notification in the background")
	}
	seq := desktopSeq("New message from \x1b]0;evil\x07bob;x", "hi")
	if strings.Count(seq, "\x1b") != 1 || strings.Count(seq, "\x07") != 1 || strings.Count(seq, ";") != 3 {
		t.Fatalf("unsafe sequence: %q", seq)
	}
	m.notifyMode = "app"
	if m.desktop("t", "b") != nil {
		t.Fatal("desktop notification with notify = app")
	}
}

func TestQRSizes(t *testing.T) {
	t.Parallel()
	full := "beluga://invite/" + strings.Repeat("A", 1090) // what 16 addresses made (the user's screenshot)
	if art, w, h, _ := qrRender(full, 114, 33); art != "" || w == 0 || h == 0 {
		t.Fatalf("a full invite should not fit a 120x42 terminal: art=%v need %dx%d", art != "", w, h)
	}
	one := "beluga://invite/" + strings.Repeat("A", 190) // one address, about what a real compact invite is
	art, _, _, quarter := qrRender(one, 114, 33)
	if art == "" || quarter || len(strings.Split(art, "\n")) > 33 {
		t.Fatalf("one-address invite in a full-size terminal: art=%v quarter=%v", art != "", quarter)
	}
	if art, _, _, quarter := qrRender(one, 50, 34); art == "" || !quarter {
		t.Fatalf("narrow window: want the quarter-block fallback, got art=%v quarter=%v", art != "", quarter)
	}
}

func TestQRStepsDownToFit(t *testing.T) {
	t.Parallel()
	m := loaded(t, &fakeNode{}, "")
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 42}) // a full-size terminal, as in the screenshot
	m = next.(Model)
	cmd := openQR(&m)
	o := m.ov.(*qrOverlay)
	_ = cmd
	o.msg(&m, qrInviteMsg{uri: "beluga://invite/" + strings.Repeat("A", 1090)})
	if o.uri != "" || o.hints != 2 {
		t.Fatalf("too big: want a retry with 2 addresses, got uri=%q hints=%d", o.uri, o.hints)
	}
	o.msg(&m, qrInviteMsg{uri: "beluga://invite/" + strings.Repeat("A", 190)})
	if o.uri == "" {
		t.Fatal("a fitting invite was not shown")
	}
}

func TestClickOutsideSwitchesInsteadOfTrapping(t *testing.T) {
	t.Parallel()
	m := loaded(t, &fakeNode{}, "")
	m = clickOn(t, m, "menu:help")
	m = clickOn(t, m, "contact:1") // the dialog doesn't trap the click
	if m.ov != nil || m.sel != 1 {
		t.Fatalf("click outside help: overlay %T sel %d", m.ov, m.sel)
	}
	m = clickOn(t, m, "menu:invite")
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyF4})
	m = next.(Model)
	if _, ok := m.ov.(*settingsOverlay); !ok {
		t.Fatalf("F4 while Invite is open: %T", m.ov)
	}
	m = clickOn(t, m, "theme:mono")
	m.ov.key(&m, tea.KeyPressMsg{Code: tea.KeyUp})
	picked := m.theme.Name
	m = clickOn(t, m, "menu:help") // leaving Settings keeps the previewed theme for now
	if m.theme.Name != picked || !strings.Contains(m.toasts[0].text, "Save") {
		t.Fatalf("theme %q (picked %q), toasts %+v", m.theme.Name, picked, m.toasts)
	}
	if _, ok := m.ov.(helpOverlay); !ok {
		t.Fatalf("menu click while Settings open: %T", m.ov)
	}
}

func TestLeavingAFileOfferKeepsItWaiting(t *testing.T) {
	t.Parallel()
	f := &fakeNode{}
	m := loaded(t, f, "")
	m.event(eventMsg{"type": "file.offer", "transfer": "t9", "contact": "bbbb2222", "from": "bob", "name": "a.pdf", "size": float64(30 << 20)})
	m = clickOn(t, m, "contact:0")
	if m.ov != nil || len(m.offers) != 1 || len(f.accepted) != 0 {
		t.Fatalf("offer after click away: overlay %T offers %d accepted %v", m.ov, len(m.offers), f.accepted)
	}
	m = clickOn(t, m, "toast:"+itoa(m.toasts[0].id))
	if _, ok := m.ov.(*fileOfferOverlay); !ok {
		t.Fatalf("toast did not reopen the offer: %T", m.ov)
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

func TestMain(m *testing.M) {
	toastTimer = func(time.Duration, func(time.Time) tea.Msg) tea.Cmd { return nil } // no sleeping in tests
	os.Exit(m.Run())
}

// TestToastsNeverCoverControls: with a full stack of toasts, every control is still what a click on it hits.
func TestToastsNeverCoverControls(t *testing.T) {
	t.Parallel()
	m := loaded(t, &fakeNode{}, "")
	for range maxToasts {
		m.notify(lvlErr, "a long error message that wraps over two or three lines in the toast box")
	}
	check := func(ids ...string) {
		t.Helper()
		sc := m.scene()
		for _, id := range ids {
			x, y := at(t, m, id)
			if got := sc.Hit(x, y).ID(); got != id {
				t.Errorf("%s is covered by %q", id, got)
			}
		}
	}
	ids := []string{"send", "chat:file", "chat:verify", "chat:remove", "contact:0", "contact:1"}
	for _, it := range menu {
		ids = append(ids, "menu:"+it.id)
	}
	check(ids...)
	m = clickOn(t, m, "chat:remove")
	check("ov:remove", "ov:cancel")
}

func TestPresenceDotsAndHeader(t *testing.T) {
	t.Parallel()
	m := loaded(t, &fakeNode{}, "")
	visible := func() string {
		return regexp.MustCompile(`\x1b\[[0-9;:]*[a-zA-Z]`).ReplaceAllString(m.View().Content, "")
	}
	if v := visible(); !strings.Contains(v, "○ alice") || !strings.Contains(v, "offline") {
		t.Fatal("offline contact not shown as offline")
	}
	m.event(eventMsg{"type": "contact.presence", "contact": "aaaa1111", "online": true})
	v := visible()
	if !strings.Contains(v, "● alice") || !strings.Contains(v, "· online") {
		t.Fatal("presence event not shown")
	}
	for route, words := range map[string]string{"tor": "online, through Tor", "relay": "online, through a relay", "direct": "online, directly"} {
		m.event(eventMsg{"type": "contact.route", "contact": "aaaa1111", "route": route})
		if v := visible(); !strings.Contains(v, words) {
			t.Errorf("route %s: the header doesn't say %q", route, words)
		}
	}
	m.event(eventMsg{"type": "contact.presence", "contact": "aaaa1111", "online": false})
	if v := visible(); !strings.Contains(v, "offline (messages wait)") || strings.Contains(v, "directly") {
		t.Error("offline, but the header still shows a route")
	}
}

func TestQRExplainsAnOldNode(t *testing.T) {
	t.Parallel()
	m := loaded(t, &fakeNode{}, "")
	_ = openQR(&m)
	o := m.ov.(*qrOverlay)
	hints := make([]string, 16) // an old belugad ignores max_hints and returns everything
	for i := range hints {
		hints[i] = fmt.Sprintf("/ip4/10.0.0.%d/tcp/7401", i+1)
	}
	inv := &invite.Invite{Pub: make([]byte, 32), Hints: hints, Secret: make([]byte, 16), Exp: uint64(time.Now().Add(time.Hour).Unix())} //nolint:gosec // a future time is positive
	uri, err := inv.URI()
	if err != nil {
		t.Fatal(err)
	}
	o.msg(&m, qrInviteMsg{uri: uri})
	if !strings.Contains(o.err, "older than this app") || o.uri == "" {
		t.Fatalf("err %q uri %v", o.err, o.uri != "")
	}
}
