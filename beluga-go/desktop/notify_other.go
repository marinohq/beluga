//go:build !linux

package main

import (
	"context"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

// notifier is Wails' notification service, not registered with Wails, so the page can't send notifications itself.
type notifier struct {
	s *notifications.NotificationService
}

// notePrefix marks our notifications for the system.
const notePrefix = "beluga-"

// newNotifier starts the service; clicked gets the id of a notification the user clicked.
func newNotifier(clicked func(id string)) (*notifier, error) {
	s := notifications.New()
	s.OnNotificationResponse(func(r notifications.NotificationResult) {
		id, ours := strings.CutPrefix(r.Response.ID, notePrefix)
		if r.Error == nil && ours && r.Response.ActionIdentifier == notifications.DefaultActionIdentifier {
			clicked(id)
		}
	})
	return &notifier{s}, s.ServiceStartup(context.Background(), application.ServiceOptions{})
}

func (n *notifier) show(id, title, body string) {
	_ = n.s.SendNotification(notifications.NotificationOptions{ID: notePrefix + id, Title: title, Body: body})
}

func (n *notifier) close() error { return n.s.ServiceShutdown() }
