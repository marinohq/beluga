//go:build !linux

package main

import (
	"context"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

// notifier is Wails' notification service, not registered with Wails, so the page can't send notifications itself.
type notifier struct {
	s *notifications.NotificationService
}

func newNotifier() (*notifier, error) {
	s := notifications.New()
	return &notifier{s}, s.ServiceStartup(context.Background(), application.ServiceOptions{})
}

func (n *notifier) show(id, title, body string) {
	_ = n.s.SendNotification(notifications.NotificationOptions{ID: "beluga-" + id, Title: title, Body: body})
}

func (n *notifier) close() error { return n.s.ServiceShutdown() }
