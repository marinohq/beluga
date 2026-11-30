//go:build linux

package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"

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

// Without a D-Bus session bus, Wails' Linux notifier leaves its connection nil and panics on SendNotification.
// ServiceStartup must leave notifications disabled so incoming messages never crash the desktop app.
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
		notes: notifications.New(),
	}
	b.svc.Notify = func(title, body string) {
		_ = b.notes.SendNotification(notifications.NotificationOptions{ID: "beluga-test", Title: title, Body: body})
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
		case <-time.After(5 * time.Second):
			t.Fatalf("timed out waiting for %q", want)
		}
	}
	if err := b.ServiceShutdown(); err != nil {
		t.Fatalf("ServiceShutdown: %v", err)
	}
}
