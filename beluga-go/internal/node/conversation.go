package node

import (
	"context"
	"encoding/hex"
	"errors"
	"log/slog"

	"github.com/marinohq/beluga/beluga-go/internal/store"
)

// What the user does with a conversation on this device: nothing here goes on the wire but a read receipt.

// ReadChat records that the user saw a conversation up to the message id ("" for all of it). Only this node's own
// clients learn it (chat.read), unless the user turned read receipts on: then the contact gets a READ (spec §5.6).
func (n *Node) ReadChat(ctx context.Context, ref, id string) (map[string]any, error) {
	c, err := n.find(ref)
	if err != nil {
		return nil, err
	}
	var mid []byte
	if id != "" {
		if mid, err = messageID(id); err != nil {
			return nil, err
		}
	}
	unread, err := n.store.MarkRead(ctx, c.Pub, mid)
	if errors.Is(err, store.ErrNoMessage) {
		return nil, userErr("no such message")
	}
	if err != nil {
		return nil, err
	}
	out := map[string]any{"contact": c.Short(), "unread": unread}
	n.events.emit("chat.read", Event{"contact": c.Short(), "unread": unread})
	n.sendReceipt(ctx, c.Pub) // a READ for the contact, only when the user turned receipts on
	return out, nil
}

// messageID reads an ID as the node gives them out: lower-case hex, one way to write each.
func messageID(id string) ([]byte, error) {
	b, err := hex.DecodeString(id)
	if err != nil || hex.EncodeToString(b) != id {
		return nil, userErr("no such message")
	}
	return b, nil
}

// DeleteMessage removes a message from this device. A pending message or waiting file doesn't go any more; a file on
// disk stays. The contact's copy is theirs.
func (n *Node) DeleteMessage(ctx context.Context, ref, id string) (map[string]any, error) {
	c, err := n.find(ref)
	if err != nil {
		return nil, err
	}
	mid, err := messageID(id)
	if err != nil {
		return nil, err
	}
	if !n.claimItem(mid) {
		// A file that is being sent, or a message that another call deletes right now.
		if m, err := n.store.GetMessage(ctx, c.Pub, mid); err != nil || m.File == nil || !m.Outgoing {
			return nil, userErr("no such message")
		}
		return nil, userErr("that file is being sent right now")
	}
	defer n.releaseItem(mid)
	err = n.store.DeleteMessage(ctx, c.Pub, mid)
	if errors.Is(err, store.ErrNoMessage) {
		return nil, userErr("no such message")
	}
	if err != nil {
		return nil, err
	}
	n.events.emit("chat.deleted", Event{"contact": c.Short(), "id": id, "unread": n.unread(c.Pub)})
	return map[string]any{"contact": c.Short(), "id": id, "deleted": true}, nil
}

// Search returns the messages whose text or file name contains query, newest first (store.Search). ref "" searches all
// conversations.
func (n *Node) Search(ctx context.Context, ref, query string, limit int, fits func(Message) bool) ([]Message, bool, error) {
	var pub []byte
	if ref != "" {
		c, err := n.find(ref)
		if err != nil {
			return nil, false, err
		}
		pub = c.Pub
	}
	var f func(store.Message) bool
	if fits != nil {
		f = func(m store.Message) bool { return fits(Message{m}) }
	}
	ms, more, err := n.store.Search(ctx, pub, query, limit, f)
	if err != nil {
		return nil, false, err
	}
	out := make([]Message, len(ms))
	for i, m := range ms {
		out[i] = Message{m}
	}
	return out, more, nil
}

func (n *Node) unread(pub []byte) int {
	u, err := n.store.Unread(n.life, pub)
	if err != nil {
		slog.Debug("unread count", "err", err)
	}
	return u
}
