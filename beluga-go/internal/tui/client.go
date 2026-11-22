package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/marinohq/beluga/beluga-go/internal/client"
)

// The connection code is shared with the desktop app (internal/client).
type (
	API     = client.API
	Events  = client.Events
	Contact = client.Contact
	Message = client.Message
)

// Connect opens the call and event connections to the node's socket.
func Connect(socket string) (API, Events, func(), error) { return client.Connect(socket) }

// longCall runs a call that may take minutes on a connection of its own.
func longCall(a API, method string, params, out any) error {
	return client.LongCall(a, method, params, out)
}

// eventMsg is one node event; eventsClosedMsg ends the stream (the node stopped).
type (
	eventMsg        map[string]any
	eventsClosedMsg struct{ err error }
)

// waitEvent reads the next event. The model re-issues it after every event, so exactly one read is outstanding.
func waitEvent(ev Events) tea.Cmd {
	return func() tea.Msg {
		e, err := ev.Next()
		if err != nil {
			return eventsClosedMsg{err}
		}
		return eventMsg(e)
	}
}
