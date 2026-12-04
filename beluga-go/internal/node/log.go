package node

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"

	"github.com/marinohq/beluga/beluga-go/internal/chat"
	"github.com/marinohq/beluga/beluga-go/internal/p2p"
	"github.com/marinohq/beluga/beluga-go/internal/store"
	"github.com/marinohq/beluga/beluga-go/internal/wire"
)

// The conversation log (chat 0.3.0, spec §5.6, ADR 0019): replies, stickers, reactions, edits, deletes for both
// and read receipts. Messages and events are stored first and sent by the outbox, like any message; the protocol a
// stream negotiated decides how they are written, so nothing stored is tied to a version.

// stateRead is what History shows for an outgoing message the contact read (receipts on both sides). It is never
// stored: the contact's READ is.
const stateRead = "read"

func isLog(s stream) bool { return s.proto() == p2p.ProtoChatLog }

// bodyFor writes a stored message for the stream's version. A 0.2.0 contact gets texts without their reply and
// stickers as a short text.
func bodyFor(m store.Message, log bool) wire.Body {
	switch {
	case log && m.Sticker != nil:
		return &wire.Sticker{Pack: m.Sticker.Pack, Index: m.Sticker.Index, ReplyTo: m.ReplyTo, SentAtMS: m.SentAtMS,
			Lamport: max(m.Lamport, 1)}
	case log:
		return &wire.Text{Text: m.Text, SentAtMS: m.SentAtMS, ReplyTo: m.ReplyTo, Lamport: max(m.Lamport, 1)}
	case m.Sticker != nil:
		return &wire.ChatMsg{Text: "[sticker]", SentAtMS: m.SentAtMS}
	}
	return &wire.ChatMsg{Text: m.Text, SentAtMS: m.SentAtMS}
}

func eventBody(e store.Event) wire.Body {
	switch e.Type {
	case wire.TypeReact:
		return &wire.React{Target: e.Target, Emoji: e.Emoji, Lamport: e.Lamport}
	case wire.TypeEdit:
		return &wire.Edit{Target: e.Target, Text: e.Text, Lamport: e.Lamport}
	case wire.TypeDelete:
		return &wire.Delete{Target: e.Target, Lamport: e.Lamport}
	}
	return &wire.Read{Lamport: e.Lamport}
}

func (n *Node) hasEvents(ctx context.Context, pub []byte) bool {
	es, err := n.store.PendingEvents(ctx, pub)
	return err != nil || len(es) > 0
}

// sendEvents sends the contact's waiting events on an open stream. A 0.2.0 contact can't take them: they are
// dropped, and the user's clients hear chat.too_old.
func (n *Node) sendEvents(ctx context.Context, s stream, pub []byte) error {
	es, err := n.store.PendingEvents(ctx, pub)
	if err != nil {
		return err
	}
	log := isLog(s)
	for _, e := range es {
		if log {
			s.ExtendDeadline()
			if err := chat.SendWithID(s, e.ID, eventBody(e)); err != nil {
				return err
			}
		}
		if err := n.store.EventDone(context.WithoutCancel(ctx), pub, e.ID); err != nil {
			return err
		}
		if !log {
			c, _ := n.store.Get(pub)
			n.events.emit("chat.too_old", Event{"contact": c.Short(), "event": eventName(e.Type)})
		}
	}
	return nil
}

func eventName(t uint64) string {
	switch t {
	case wire.TypeReact:
		return "react"
	case wire.TypeEdit:
		return "edit"
	case wire.TypeDelete:
		return "delete"
	}
	return "read"
}

// queueEvent stores an event the user made and lets the outbox send it now.
func (n *Node) queueEvent(ctx context.Context, e store.Event) error {
	if err := n.store.AddEvent(ctx, e); err != nil {
		return err
	}
	n.sendSoon(e.Contact)
	return nil
}

// sendSoon puts a contact on the outbox's schedule, due now.
func (n *Node) sendSoon(pub []byte) {
	n.keepWaiting(pub)
	n.mu.Lock()
	n.out.backoff[hex.EncodeToString(pub)] = 0
	n.mu.Unlock()
	n.showedUp(pub)
}

// change makes an event of the user's, applies it here and queues it for the contact.
func (n *Node) change(ctx context.Context, ref, id string, e store.Event) (Message, error) {
	c, err := n.find(ref)
	if err != nil {
		return Message{}, err
	}
	target, err := messageID(id)
	if err != nil {
		return Message{}, err
	}
	if e.ID, err = newID(); err != nil {
		return Message{}, err
	}
	e.Contact, e.Target = c.Pub, target
	if e.Lamport, err = n.store.Tick(ctx, c.Pub); err != nil {
		return Message{}, err
	}
	m, _, err := n.store.Apply(ctx, e, false)
	switch {
	case errors.Is(err, store.ErrNoMessage):
		return Message{}, userErr("no such message")
	case errors.Is(err, store.ErrRefused):
		return Message{}, userErr("you can only change your own messages")
	case err != nil:
		return Message{}, err
	}
	if err := n.queueEvent(ctx, e); err != nil {
		return Message{}, err
	}
	n.events.emit("chat.updated", Event{"message": Message{m}.Public()})
	return Message{m}, nil
}

// React sets the user's reaction to a message, or removes it with an empty emoji.
func (n *Node) React(ctx context.Context, ref, id, emoji string) (Message, error) {
	if len(emoji) > wire.MaxEmoji || !wire.ValidDisplayName(emoji) {
		return Message{}, userErr(fmt.Sprintf("emoji: at most %d bytes", wire.MaxEmoji))
	}
	return n.change(ctx, ref, id, store.Event{Type: wire.TypeReact, Emoji: emoji})
}

// Edit replaces the text of one of the user's own messages.
func (n *Node) Edit(ctx context.Context, ref, id, text string) (Message, error) {
	if text == "" || len(text) > wire.MaxText {
		return Message{}, userErr("message too long")
	}
	return n.change(ctx, ref, id, store.Event{Type: wire.TypeEdit, Text: text})
}

// DeleteForBoth deletes one of the user's own messages here and asks the contact's node to delete it too. That is a
// request: the contact's software decides (spec §5.6).
func (n *Node) DeleteForBoth(ctx context.Context, ref, id string) (Message, error) {
	return n.change(ctx, ref, id, store.Event{Type: wire.TypeDelete})
}

// Receipts reports whether the user turned read receipts on.
func (n *Node) Receipts() bool { return n.store.Settings().Receipts }

// SetReceipts turns read receipts on or off (off by default, ADR 0019). Off, the node sends no READ and shows none.
func (n *Node) SetReceipts(ctx context.Context, on bool) (map[string]any, error) {
	if err := n.store.SetReceipts(ctx, on); err != nil {
		return nil, err
	}
	return map[string]any{"on": on}, nil
}

// sendReceipt queues a READ for everything the user has seen of the conversation, when receipts are on.
func (n *Node) sendReceipt(ctx context.Context, pub []byte) {
	if !n.Receipts() {
		return
	}
	id, err := newID()
	if err != nil {
		return
	}
	l, err := n.store.Tick(ctx, pub)
	if err != nil {
		return
	}
	if err := n.queueEvent(ctx, store.Event{ID: id, Contact: pub, Type: wire.TypeRead, Lamport: l}); err != nil {
		slog.Debug("could not queue a read receipt", "err", err)
	}
}

// receive records a message or event from a contact (serveChat). An error means it wasn't recorded and isn't
// acknowledged, so the contact sends it again.
func (n *Node) receive(pub, id []byte, b wire.Body) error {
	switch b := b.(type) {
	case *wire.ChatMsg:
		return n.receiveMessage(store.Message{ID: id, Contact: pub, Text: b.Text, SentAtMS: b.SentAtMS})
	case *wire.Text:
		return n.receiveMessage(store.Message{ID: id, Contact: pub, Text: b.Text, SentAtMS: b.SentAtMS,
			ReplyTo: b.ReplyTo, Lamport: b.Lamport})
	case *wire.Sticker:
		return n.receiveMessage(store.Message{ID: id, Contact: pub, SentAtMS: b.SentAtMS, ReplyTo: b.ReplyTo,
			Lamport: b.Lamport, Sticker: &store.Sticker{Pack: b.Pack, Index: b.Index}})
	case *wire.React:
		return n.receiveEvent(store.Event{ID: id, Contact: pub, Type: wire.TypeReact, Target: b.Target, Emoji: b.Emoji,
			Lamport: b.Lamport})
	case *wire.Edit:
		return n.receiveEvent(store.Event{ID: id, Contact: pub, Type: wire.TypeEdit, Target: b.Target, Text: b.Text,
			Lamport: b.Lamport})
	case *wire.Delete:
		return n.receiveEvent(store.Event{ID: id, Contact: pub, Type: wire.TypeDelete, Target: b.Target,
			Lamport: b.Lamport})
	case *wire.Read:
		if err := n.store.Observe(n.life, pub, b.Lamport); err != nil {
			return err
		}
		if !n.Receipts() { // reciprocal: off, the contact's receipts aren't shown either
			return nil
		}
		changed, err := n.store.SetReadL(n.life, pub, b.Lamport)
		if err != nil || !changed {
			return err
		}
		c, _ := n.store.Get(pub)
		n.events.emit("chat.read_by", Event{"contact": c.Short(), "lamport": b.Lamport})
		return nil
	}
	return fmt.Errorf("node: unexpected %T on a chat stream", b)
}

func (n *Node) receiveMessage(sm store.Message) error {
	pub := sm.Contact
	sm.SentAtMS, sm.State = min(sm.SentAtMS, store.MaxSentAtMS), store.StateReceived
	if sm.Lamport > 0 {
		if err := n.store.Observe(n.life, pub, sm.Lamport); err != nil {
			return err
		}
	}
	m := Message{sm}
	added, err := n.store.AddContactMessage(n.life, m.Message)
	if err != nil {
		slog.Warn("could not record a received message; not acknowledging it", "err", err)
		return err // no ACK: the sender keeps it pending and sends it again
	}
	if !added {
		return nil // a retry whose ACK was lost (spec §5.2): ACK it again, record it once
	}
	name := ""
	if c, ok := n.store.Get(pub); ok {
		name = c.Name
	}
	// Events that arrived before it (they travel on other streams) apply now.
	early, err := n.store.TakeOrphans(n.life, pub, m.ID)
	if err != nil {
		slog.Debug("could not read early events", "err", err)
	}
	for _, e := range early {
		if got, out, err := n.store.Apply(n.life, e, true); err == nil && out == store.Applied {
			m = Message{got}
		}
	}
	n.events.emit("chat.message", Event{"message": m.Public(), "name": name, "unread": n.unread(pub)})
	return nil
}

func (n *Node) receiveEvent(e store.Event) error {
	if err := n.store.Observe(n.life, e.Contact, e.Lamport); err != nil {
		return err
	}
	m, out, err := n.store.Apply(n.life, e, true)
	if err != nil {
		return err
	}
	if out == store.Applied {
		n.events.emit("chat.updated", Event{"message": Message{m}.Public()})
	}
	return nil // stale, refused and early events are acknowledged too, so that they aren't sent forever
}

func newID() ([]byte, error) {
	id := make([]byte, wire.IDLen)
	if _, err := rand.Read(id); err != nil {
		return nil, fmt.Errorf("node: random id: %w", err)
	}
	return id, nil
}
