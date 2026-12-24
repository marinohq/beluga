package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

type fakeNotifications struct{ calls chan []any }

func (f fakeNotifications) Notify(app string, replaces uint32, icon, title, body string, actions []string, hints map[string]dbus.Variant, _ int32) (uint32, *dbus.Error) {
	f.calls <- []any{app, replaces, icon, title, body, hints["desktop-entry"].Value(), strings.Join(actions, "|")}
	return 7, nil
}

func TestNotifier(t *testing.T) {
	daemon, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("no dbus-daemon")
	}
	// A bus of the test's own that starts no services.
	dir := t.TempDir()
	conf := dir + "/bus.conf"
	if err := os.WriteFile(conf, []byte(`<busconfig><type>session</type><listen>unix:dir=`+dir+`</listen><policy context="default"><allow send_destination="*" eavesdrop="true"/><allow eavesdrop="true"/><allow own="*"/></policy></busconfig>`), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), daemon, "--config-file="+conf, "--nofork", "--print-address=1") //nolint:gosec // the test's own files
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	buf := make([]byte, 512)
	k, err := out.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	addr := strings.TrimSpace(string(buf[:k]))
	conn, err := dbus.Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	f := fakeNotifications{make(chan []any, 2)}
	if err := conn.Export(f, "/org/freedesktop/Notifications", "org.freedesktop.Notifications"); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.RequestName("org.freedesktop.Notifications", 0); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", addr)
	t.Setenv("XDG_CACHE_HOME", dir)
	clicks := make(chan string, 2)
	n, err := newNotifier(func(id string) { clicks <- id })
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = n.close() }()
	n.show("chat-a", "New message from Bob", "")
	n.show("chat-a", "2 new messages from Bob", "")
	first, second := <-f.calls, <-f.calls
	if first[0] != "Beluga" || first[1] != uint32(0) || first[3] != "New message from Bob" || first[5] != "beluga-desktop" {
		t.Errorf("first: %v", first)
	}
	if second[1] != uint32(7) || second[3] != "2 new messages from Bob" {
		t.Errorf("not replaced: %v", second)
	}
	// Without an action a desktop doesn't tell of clicks.
	if first[6] != "default|Open" {
		t.Errorf("actions %v", first[6])
	}
	// A click on another program's notification, another action, then a click on ours: only the last one counts.
	for _, c := range []struct {
		id     uint32
		action string
	}{{8, "default"}, {7, "other"}, {7, "default"}} {
		if err := conn.Emit("/org/freedesktop/Notifications", "org.freedesktop.Notifications.ActionInvoked", c.id, c.action); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case id := <-clicks:
		if id != "chat-a" {
			t.Errorf("clicked %q", id)
		}
	case <-time.After(time.Minute): // a ceiling, not a delay
		t.Fatal("the click never came")
	}
	if len(clicks) != 0 {
		t.Errorf("another click: %q", <-clicks)
	}
	if b, err := os.ReadFile(first[2].(string)); err != nil || len(b) == 0 { //nolint:forcetypeassert // a string above
		t.Errorf("no icon at %v: %v", first[2], err)
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "")
	if _, err := newNotifier(nil); err == nil {
		t.Error("a bus out of nowhere")
	}
}
