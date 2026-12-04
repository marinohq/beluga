package node

import (
	"context"
	"encoding/hex"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/chat"
	"github.com/marinohq/beluga/beluga-go/internal/p2p"
	"github.com/marinohq/beluga/beluga-go/internal/store"
	"github.com/marinohq/beluga/beluga-go/internal/wire"
)

// Outbox (design rule 4, "waiting is normal"): a message that can't go now is stored as pending and sent when the
// contact shows up. "Shows up" means: it connects to us or we to it (libp2p identify), it opens a chat stream, it is
// heard on the LAN, or a retry with backoff succeeds. Retries reuse the message ID, so the receiver records it once.

const (
	outboxTick   = 15 * time.Second
	firstBackoff = 30 * time.Second
	maxBackoff   = 15 * time.Minute
	flushTimeout = 2 * streamTimeout
	// sendTimeout bounds the first attempt in SendChat, so a user whose friend is offline hears "pending" quickly.
	sendTimeout = 10 * time.Second
)

// outbox is the retry state per contact (hex public key), guarded by Node.mu.
type outbox struct {
	waiting map[string]time.Time     // contacts with pending messages -> next attempt
	backoff map[string]time.Duration // current backoff per waiting contact
	locks   map[string]flushLock     // one flush per contact at a time
	files   map[string]*sync.Mutex   // one round of file retries per contact at a time
	kick    chan []byte              // a contact showed up
}

func newOutbox() outbox {
	return outbox{
		waiting: map[string]time.Time{}, backoff: map[string]time.Duration{}, locks: map[string]flushLock{},
		files: map[string]*sync.Mutex{},
		kick:  make(chan []byte, 64),
	}
}

// SendChat stores the message and tries to deliver it now. If the contact can't be reached it stays pending
// (State "pending") and goes out later; that is not an error. A contact that already has pending messages gets the
// new one queued behind them, so order is kept.
func (n *Node) SendChat(ctx context.Context, ref, text string) (Message, error) {
	return n.Send(ctx, ref, Draft{Text: text})
}

// Draft is a message the user is sending: a text or a sticker, perhaps a reply.
type Draft struct {
	Text    string
	Sticker *store.Sticker
	ReplyTo []byte // nil: not a reply
}

// Send is SendChat for any message: a text or a sticker, and perhaps a reply to a message in the conversation.
func (n *Node) Send(ctx context.Context, ref string, d Draft) (Message, error) {
	c, err := n.find(ref)
	if err != nil {
		return Message{}, err
	}
	now := uint64(time.Now().UnixMilli()) //nolint:gosec // after 1970
	var body wire.Body = &wire.Text{Text: d.Text, SentAtMS: now, ReplyTo: d.ReplyTo, Lamport: 1}
	if d.Sticker != nil {
		body = &wire.Sticker{Pack: d.Sticker.Pack, Index: d.Sticker.Index, ReplyTo: d.ReplyTo, SentAtMS: now, Lamport: 1}
	}
	env, err := wire.NewEnvelope(body) // the limits the contact will check
	if err != nil {
		if d.Sticker != nil {
			return Message{}, userErr("no such sticker")
		}
		return Message{}, userErr("message too long")
	}
	if d.ReplyTo != nil {
		if _, err := n.store.GetMessage(ctx, c.Pub, d.ReplyTo); err != nil {
			return Message{}, userErr("no such message")
		}
	}
	l, err := n.store.Tick(ctx, c.Pub)
	if err != nil {
		return Message{}, err
	}
	m := Message{store.Message{
		ID: env.ID, Contact: c.Pub, Outgoing: true, Text: d.Text, SentAtMS: now, State: store.StatePending,
		ReplyTo: d.ReplyTo, Lamport: l, Sticker: d.Sticker,
	}}
	if d.Sticker != nil {
		m.Text = ""
	}
	if _, err := n.store.AddContactMessage(ctx, m.Message); err != nil {
		return Message{}, err
	}
	n.events.emit("chat.sent", Event{"message": m.Public()})
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	if n.isWaiting(c.Pub) {
		_ = n.flush(ctx, c.Pub) // older messages first; the new one goes in the same round
	} else if err := n.deliverOne(ctx, c, m); err != nil {
		n.wait(c.Pub)
	}
	if hist, err := n.store.Pending(context.WithoutCancel(ctx), c.Pub); err == nil && !containsID(hist, m.ID) {
		m.State = store.StateDelivered
	}
	return m, nil
}

func containsID(ms []store.Message, id []byte) bool {
	for _, m := range ms {
		if string(m.ID) == string(id) {
			return true
		}
	}
	return false
}

// deliverOne sends a single message on its own stream (concurrent sends to one contact run in parallel).
func (n *Node) deliverOne(ctx context.Context, c store.Contact, m Message) error {
	s, err := n.open(ctx, c.Pub, c.Hints, p2p.ProtoChatLog, p2p.ProtoChat)
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()
	if err := chat.SendHints(s, n.Hints()); err != nil {
		return err
	}
	if err := chat.SendWithID(s, m.ID, bodyFor(m.Message, isLog(s))); err != nil {
		return err
	}
	n.delivered(m)
	return nil
}

// delivered records an ACK. It uses the node's lifetime, not the caller's context: the contact has the message, so
// a caller that gives up now must not leave it marked pending.
func (n *Node) delivered(m Message) {
	if err := n.store.SetState(n.life, m.Contact, m.ID, store.StateDelivered); err != nil {
		slog.Warn("could not record a delivery", "err", err)
		return
	}
	m.State = store.StateDelivered
	n.events.emit("chat.state", Event{"message": m.Public()})
}

// flush sends a contact's pending messages, oldest first, on one stream. Only one flush per contact runs at a time.
// Waiting for a running flush honours ctx (B2): a caller that gives up leaves the contact on the schedule, and the
// running flush picks up messages stored while it was sending before it calls the contact done.
func (n *Node) flush(ctx context.Context, pub []byte) error {
	lock := n.contactLock(pub)
	if err := lock.lock(ctx); err != nil {
		n.keepWaiting(pub)
		return err
	}
	defer lock.unlock()
	pending, err := n.store.Pending(ctx, pub)
	if err != nil {
		return err
	}
	if len(pending) == 0 && !n.hasEvents(ctx, pub) {
		n.done(pub)
		n.keepUnsent(pub)
		n.retryFiles(pub)
		return nil
	}
	c, ok := n.store.Get(pub) // fresh hints
	if !ok {
		n.done(pub)
		return errors.New("node: contact removed")
	}
	ctx, cancel := context.WithTimeout(ctx, flushTimeout)
	defer cancel()
	s, err := n.open(ctx, c.Pub, c.Hints, p2p.ProtoChatLog, p2p.ProtoChat)
	if err != nil {
		n.wait(pub)
		return err
	}
	defer func() { _ = s.Close() }()
	if err := chat.SendHints(s, n.Hints()); err != nil {
		n.wait(pub)
		return err
	}
	sent := map[string]bool{}
	stop := func(err error) error { // try the rest later; from the first step again if this round got anywhere
		if len(sent) > 0 {
			n.resetBackoff(pub)
		}
		n.wait(pub)
		return err
	}
	for len(pending) > 0 {
		for _, m := range pending {
			if err := ctx.Err(); err != nil { // new messages may keep coming: the round still ends
				return stop(err)
			}
			if _, err := n.store.GetMessage(ctx, pub, m.ID); errors.Is(err, store.ErrNoMessage) {
				sent[string(m.ID)] = true // deleted meanwhile: it doesn't go
				continue
			}
			s.ExtendDeadline()
			if err := chat.SendWithID(s, m.ID, bodyFor(m, isLog(s))); err != nil {
				return stop(err)
			}
			sent[string(m.ID)] = true
			n.delivered(Message{m})
		}
		// A send that gave up waiting for this flush left its message pending: send it too.
		if pending, err = n.unsent(ctx, pub, sent); err != nil {
			return stop(err)
		}
	}
	if err := n.sendEvents(ctx, s, pub); err != nil { // after the messages they may point at
		return stop(err)
	}
	n.done(pub)
	n.keepUnsent(pub)
	slog.Debug("pending messages delivered", "count", len(sent))
	n.retryFiles(pub) // messages first, then files
	return nil
}

// keepUnsent puts pub back on the schedule if it still has pending messages, after done took it off: a message
// stored since the last look (its sender saw the contact waiting and left it to the flush), or one whose ACK
// couldn't be recorded. A message stored after this look finds the contact off the schedule and is sent directly.
func (n *Node) keepUnsent(pub []byte) {
	left, err := n.store.Pending(n.life, pub)
	if err != nil || len(left) > 0 || n.hasEvents(n.life, pub) {
		n.wait(pub)
	}
}

// retryFiles sends a contact's waiting file items again, oldest first, in the background: a file can take minutes,
// and messages must not wait behind it. The first one that can't reach the contact ends the round (sendClaimed
// puts the contact back on the outbox's schedule).
func (n *Node) retryFiles(pub []byte) {
	k := hex.EncodeToString(pub)
	n.mu.Lock()
	lock, ok := n.out.files[k]
	if !ok {
		lock = &sync.Mutex{}
		n.out.files[k] = lock
	}
	n.mu.Unlock()
	if !lock.TryLock() {
		return // a round is already running
	}
	go func() {
		defer lock.Unlock()
		items, err := n.store.WaitingFiles(n.life, pub)
		if err != nil || len(items) == 0 {
			return
		}
		c, ok := n.store.Get(pub)
		if !ok {
			return
		}
		for _, m := range items {
			if n.life.Err() != nil {
				return
			}
			if _, err := n.resend(n.life, c, m); err != nil {
				if cur, gerr := n.store.GetMessage(n.life, pub, m.ID); gerr == nil && cur.State == store.StateWaiting {
					return // unreachable again: the next showing-up starts a new round
				}
			}
		}
	}()
}

// unsent returns pub's pending messages that this flush hasn't sent yet.
func (n *Node) unsent(ctx context.Context, pub []byte, sent map[string]bool) ([]store.Message, error) {
	all, err := n.store.Pending(ctx, pub)
	if err != nil {
		return nil, err
	}
	var out []store.Message
	for _, m := range all {
		if !sent[string(m.ID)] {
			out = append(out, m)
		}
	}
	return out, nil
}

// flushLock is a one-slot semaphore: unlike sync.Mutex, waiting for it can be given up when a context ends.
type flushLock chan struct{}

func (l flushLock) lock(ctx context.Context) error {
	select {
	case l <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (l flushLock) unlock() { <-l }

func (n *Node) contactLock(pub []byte) flushLock {
	k := hex.EncodeToString(pub)
	n.mu.Lock()
	defer n.mu.Unlock()
	l, ok := n.out.locks[k]
	if !ok {
		l = make(flushLock, 1)
		n.out.locks[k] = l
	}
	return l
}

func (n *Node) isWaiting(pub []byte) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	_, ok := n.out.waiting[hex.EncodeToString(pub)]
	return ok
}

// wait schedules the next attempt for pub, doubling the backoff up to maxBackoff. A contact that was removed meanwhile
// is taken off the schedule instead.
func (n *Node) wait(pub []byte) {
	if !n.store.IsContact(pub) {
		n.done(pub)
		return
	}
	k := hex.EncodeToString(pub)
	n.mu.Lock()
	defer n.mu.Unlock()
	b := n.out.backoff[k]
	switch {
	case b == 0:
		b = firstBackoff
	case b < maxBackoff:
		b = min(2*b, maxBackoff)
	}
	n.out.backoff[k] = b
	n.out.waiting[k] = time.Now().Add(b)
}

// keepWaiting schedules pub unless it already is.
func (n *Node) keepWaiting(pub []byte) {
	if !n.isWaiting(pub) {
		n.wait(pub)
	}
}

func (n *Node) resetBackoff(pub []byte) {
	n.mu.Lock()
	defer n.mu.Unlock()
	delete(n.out.backoff, hex.EncodeToString(pub))
}

func (n *Node) done(pub []byte) {
	k := hex.EncodeToString(pub)
	n.mu.Lock()
	defer n.mu.Unlock()
	delete(n.out.waiting, k)
	delete(n.out.backoff, k)
}

// showedUp tells the outbox that a contact is reachable now: its pending messages go at once.
func (n *Node) showedUp(pub []byte) {
	if !n.isWaiting(pub) {
		return
	}
	select {
	case n.out.kick <- pub:
	default: // the outbox is already busy; the next tick catches it
	}
}

// runOutbox retries pending messages until ctx ends: on start, when a contact shows up, and on backoff.
func (n *Node) runOutbox(ctx context.Context) {
	pending, _ := n.store.Pending(ctx, nil)      //nolint:errcheck // nothing to retry if the store can't say
	files, _ := n.store.WaitingFiles(ctx, nil)   //nolint:errcheck // idem
	events, _ := n.store.PendingEvents(ctx, nil) //nolint:errcheck // idem
	now := time.Now()
	n.mu.Lock()
	for _, m := range append(pending, files...) {
		n.out.waiting[hex.EncodeToString(m.Contact)] = now
	}
	for _, e := range events {
		n.out.waiting[hex.EncodeToString(e.Contact)] = now
	}
	n.mu.Unlock()
	tick := time.NewTicker(outboxTick)
	defer tick.Stop()
	n.retryDue(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case pub := <-n.out.kick:
			n.mu.Lock()
			k := hex.EncodeToString(pub)
			if _, ok := n.out.waiting[k]; ok {
				n.out.waiting[k] = time.Now()
				n.out.backoff[k] = 0
			}
			n.mu.Unlock()
			n.retryDue(ctx)
		case <-tick.C:
			n.retryDue(ctx)
		}
	}
}

// retryDue starts a flush for every waiting contact whose next attempt is due.
func (n *Node) retryDue(ctx context.Context) {
	now := time.Now()
	var due [][]byte
	n.mu.Lock()
	for k, at := range n.out.waiting {
		if !at.After(now) {
			pub, _ := hex.DecodeString(k) //nolint:errcheck // keys are hex-encoded by this file
			due = append(due, pub)
			n.out.waiting[k] = now.Add(maxBackoff) // claimed; flush reschedules or clears it
		}
	}
	n.mu.Unlock()
	for _, pub := range due {
		go func() { _ = n.flush(ctx, pub) }()
	}
}
