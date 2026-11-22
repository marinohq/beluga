package tui

import "github.com/marinohq/beluga/beluga-go/internal/client"

// clean makes contact-controlled text safe to draw (client.Clean, shared with the desktop app).
func clean(s string, multiline bool) string { return client.Clean(s, multiline) }
