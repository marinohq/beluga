package main

import (
	"context"
	_ "embed"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

//go:embed build/linux/icons/128.png
var notifyIcon []byte

// notifier shows notifications over the desktop's own D-Bus interface: Wails' sends no icon there.
type notifier struct {
	conn *dbus.Conn
	icon string
	mu   sync.Mutex
	ids  map[string]uint32 // guarded by mu; what the desktop called each notification
}

func newNotifier() (*notifier, error) {
	addr := os.Getenv("DBUS_SESSION_BUS_ADDRESS")
	if addr == "" || addr == "autolaunch:" { // godbus would start a bus
		return nil, errors.New("no session bus")
	}
	conn, err := dbus.Connect(addr)
	if err != nil {
		return nil, err
	}
	return &notifier{conn: conn, icon: iconFile(), ids: map[string]uint32{}}, nil
}

// iconFile puts the icon where the notification daemon can read it; "" (no icon) if that doesn't work.
func iconFile() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	dir = filepath.Join(dir, "beluga")
	path := filepath.Join(dir, "icon.png")
	if os.MkdirAll(dir, 0o700) != nil || os.WriteFile(path, notifyIcon, 0o600) != nil {
		return ""
	}
	return path
}

// show is best effort: a desktop without a notification daemon just shows nothing.
func (n *notifier) show(id, title, body string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	const name = "org.freedesktop.Notifications"
	hints := map[string]dbus.Variant{"desktop-entry": dbus.MakeVariant("beluga-desktop"), "category": dbus.MakeVariant("im.received")}
	if n.icon != "" {
		hints["image-path"] = dbus.MakeVariant(n.icon)
	}
	var got uint32
	err := n.conn.Object(name, "/org/freedesktop/Notifications").
		CallWithContext(ctx, name+".Notify", 0, "Beluga", n.ids[id], n.icon, title, body, []string{}, hints, int32(-1)).Store(&got)
	if err != nil {
		return
	}
	if len(n.ids) > 1000 { // file offers have an id each
		clear(n.ids)
	}
	n.ids[id] = got
}

func (n *notifier) close() error { return n.conn.Close() }
