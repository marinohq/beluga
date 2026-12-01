package desktop

import (
	"errors"
	"strings"

	"github.com/marinohq/beluga/beluga-go/internal/client"
)

// Page is part of a conversation, or of a search: oldest first for a conversation, newest first for a search.
type Page struct {
	Messages []client.Message `json:"messages"`
	More     bool             `json:"more"`
}

// historyPage is how many messages HistoryBefore loads at once.
const historyPage = 200

// HistoryBefore loads the messages before the one with id before (spec/local-api.md, chat.history).
func (s *Service) HistoryBefore(short, before string) (Page, error) {
	if !shortRe.MatchString(short) || !idRe.MatchString(before) {
		return Page{}, errors.New("not a message")
	}
	return s.page("chat.history", map[string]any{"contact": short, "before": before, "limit": historyPage})
}

// Search finds messages by their text or file name, in one conversation or (short "") in all.
func (s *Service) Search(short, query string) (Page, error) {
	p := map[string]any{"query": strings.TrimSpace(query)}
	if short != "" {
		if !shortRe.MatchString(short) {
			return Page{}, errors.New("not a contact ID")
		}
		p["contact"] = short
	}
	if p["query"] == "" {
		return Page{Messages: []client.Message{}}, nil
	}
	return s.page("chat.search", p)
}

func (s *Service) page(method string, params map[string]any) (Page, error) {
	r := Page{Messages: []client.Message{}}
	if err := s.API.Call(method, params, &r); err != nil {
		return Page{}, err
	}
	for i := range r.Messages {
		s.track(&r.Messages[i])
	}
	return r, nil
}

// MarkRead records that the user saw a conversation. The node's other apps follow (chat.read); the contact learns
// nothing.
func (s *Service) MarkRead(short string) error {
	if !shortRe.MatchString(short) {
		return errors.New("not a contact ID")
	}
	s.notes.read(short)
	return s.API.Call("chat.read", map[string]any{"contact": short}, nil)
}

// DeleteMessage removes a message from this computer. The contact's copy, and a file on disk, stay.
func (s *Service) DeleteMessage(short, id string) error {
	if !shortRe.MatchString(short) || !idRe.MatchString(id) {
		return errors.New("not a message")
	}
	return s.API.Call("chat.delete", map[string]any{"contact": short, "id": id}, nil)
}
