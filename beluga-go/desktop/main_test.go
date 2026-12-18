//go:build linux

package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/marinohq/beluga/beluga-go/internal/desktop"
)

type testEvents struct{ evs []map[string]any }

func (f *testEvents) Next() (map[string]any, error) {
	if len(f.evs) == 0 {
		return nil, errors.New("closed")
	}
	e := f.evs[0]
	f.evs = f.evs[1:]
	return e, nil
}

// Without a D-Bus session bus, ServiceStartup must leave notifications disabled so incoming messages never crash the desktop app.
func TestNotificationsUnavailableDoesNotPanic(t *testing.T) {
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/nonexistent")
	_ = application.New(application.Options{Name: "Beluga"})

	got := make(chan desktop.Event, 4)
	b := &Beluga{
		svc: &desktop.Service{
			Emit: func(_ string, data any) { got <- data.(desktop.Event) },
		},
		events: &testEvents{evs: []map[string]any{
			{"type": "chat.message", "name": "Bob", "message": map[string]any{"id": "m1", "contact": "0123456789abcdef", "text": "hi"}},
		}},
	}
	if err := b.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatalf("ServiceStartup: %v", err)
	}
	for _, want := range []string{"chat.message", desktop.Stopped} {
		select {
		case ev := <-got:
			if ev.Type != want {
				t.Fatalf("event %q, want %q", ev.Type, want)
			}
		case <-time.After(time.Minute): // a ceiling, not a delay
			t.Fatalf("timed out waiting for %q", want)
		}
	}
	if err := b.ServiceShutdown(); err != nil {
		t.Fatalf("ServiceShutdown: %v", err)
	}
}

func TestWindowColourUsesChosenTheme(t *testing.T) {
	lightSys := func() bool { return false }
	darkSys := func() bool { return true }

	if got, want := windowColour(desktop.Settings{Theme: "dark", DarkTheme: "nord"}, lightSys), application.NewRGB(0x2e, 0x34, 0x40); got != want {
		t.Fatalf("dark nord: got %+v, want %+v", got, want)
	}
	if got, want := windowColour(desktop.Settings{Theme: "light", LightTheme: "gruvbox-light"}, darkSys), application.NewRGB(0xfb, 0xf1, 0xc7); got != want {
		t.Fatalf("light gruvbox-light: got %+v, want %+v", got, want)
	}
	custom := desktop.Settings{
		Theme:      "system",
		LightTheme: "my-sea",
		DarkTheme:  "my-deep",
		Custom: []desktop.CustomTheme{
			{ID: "my-sea", Name: "My Sea", Dark: false, Roles: map[string]string{"bg": "#eef5fa"}},
			{ID: "my-deep", Name: "My Deep", Dark: true, Roles: map[string]string{"bg": "#102030"}},
		},
	}
	if got, want := windowColour(custom, lightSys), application.NewRGB(0xee, 0xf5, 0xfa); got != want {
		t.Fatalf("system light custom: got %+v, want %+v", got, want)
	}
	if got, want := windowColour(custom, darkSys), application.NewRGB(0x10, 0x20, 0x30); got != want {
		t.Fatalf("system dark custom: got %+v, want %+v", got, want)
	}
	// Missing/wrong-brightness theme falls back to Beluga's default.
	if got, want := windowColour(desktop.Settings{Theme: "dark", DarkTheme: "gruvbox-light"}, darkSys), application.NewRGB(0x14, 0x1b, 0x27); got != want {
		t.Fatalf("fallback dark: got %+v, want %+v", got, want)
	}
	if got, want := windowColour(desktop.Settings{Theme: "light", LightTheme: "missing"}, lightSys), application.NewRGB(0xf6, 0xf8, 0xfb); got != want {
		t.Fatalf("fallback light: got %+v, want %+v", got, want)
	}
}

// The app runs the node in its own binary: "node" goes to the daemon, with belugad's flags, and nothing else does.
func TestNodeMode(t *testing.T) {
	if _, ok := nodeMode(nil); ok {
		t.Fatal("no arguments: the app, not the node")
	}
	if _, ok := nodeMode([]string{"--data", "x"}); ok {
		t.Fatal("app flags: the app, not the node")
	}
	if code, ok := nodeMode([]string{"node", "--help"}); !ok || code != 0 {
		t.Fatalf("node --help: code %d ok %v", code, ok)
	}
	if code, ok := nodeMode([]string{"node", "--no-such-flag"}); !ok || code == 0 {
		t.Fatalf("node with a bad flag: code %d ok %v", code, ok)
	}
}
