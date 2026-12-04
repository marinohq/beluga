package desktop

import (
	"errors"
	"strings"
	"unicode/utf8"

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
// React puts the user's emoji on a message, or takes it off with "".
func (s *Service) React(short, id, emoji string) (client.Message, error) {
	if !utf8.ValidString(emoji) || len(emoji) > MaxEmoji || (emoji != "" && cleanName(emoji) != emoji) {
		return client.Message{}, errors.New("not an emoji")
	}
	return s.change(short, id, "chat.react", map[string]any{"emoji": emoji})
}

// Edit replaces the text of one of the user's own messages, here and at the contact's.
func (s *Service) Edit(short, id, text string) (client.Message, error) {
	text, err := checkText(text)
	if err != nil {
		return client.Message{}, err
	}
	return s.change(short, id, "chat.edit", map[string]any{"text": text})
}

// DeleteForBoth deletes one of the user's own messages here and asks the contact's node to do the same.
func (s *Service) DeleteForBoth(short, id string) (client.Message, error) {
	return s.change(short, id, "chat.delete", map[string]any{"for": "both"})
}

func (s *Service) change(short, id, method string, params map[string]any) (client.Message, error) {
	if !shortRe.MatchString(short) || !idRe.MatchString(id) {
		return client.Message{}, errors.New("not a message")
	}
	params["contact"], params["id"] = short, id
	var m client.Message
	if err := s.API.Call(method, params, &m); err != nil {
		return client.Message{}, err
	}
	s.track(&m)
	return m, nil
}

func (s *Service) DeleteMessage(short, id string) error {
	if !shortRe.MatchString(short) || !idRe.MatchString(id) {
		return errors.New("not a message")
	}
	return s.API.Call("chat.delete", map[string]any{"contact": short, "id": id}, nil)
}
