package node

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/libp2p/go-libp2p/core/sec"
	ma "github.com/multiformats/go-multiaddr"

	"github.com/marinohq/beluga/beluga-go/internal/discovery/invite"
	"github.com/marinohq/beluga/beluga-go/internal/identity"
	"github.com/marinohq/beluga/beluga-go/internal/onion"
	"github.com/marinohq/beluga/beluga-go/internal/p2p"
	"github.com/marinohq/beluga/beluga-go/internal/store"
)

// ErrWaiting is an ErrUser: contact.add could not reach the inviter yet, and the node keeps trying by itself until the
// invite expires (spec/local-api.md, code 4). Not a failure: a friend on another network may be asleep, offline, or
// reachable only through Tor, which takes a while.
var ErrWaiting = userErr("your friend's Beluga isn't reachable yet; Beluga keeps trying until the invite expires")

const (
	// addRetryFirst and addRetryMax bound the pause between two background tries of one invite; it doubles each time.
	addRetryFirst = 15 * time.Second
	addRetryMax   = 5 * time.Minute
	// onionStartWait is how long a background try waits for this node's tor to come up (a first start downloads
	// the consensus; measured up to about a minute on mobile data).
	onionStartWait = 90 * time.Second
	// onionReachQuick and onionReachPatient bound the time tor gets to reach the inviter's onion service: during
	// contact.add, where the user waits, and in a background try. A first connection to an onion service often takes
	// 10 to 60 s (descriptor, introduction and rendezvous circuits).
	onionReachQuick   = 40 * time.Second
	onionReachPatient = 2 * time.Minute
)

// mayAnswerLater reports a redeem failure that another try can fix: the inviter didn't answer, as opposed to
// rejecting the invite.
func mayAnswerLater(err error) bool {
	return errors.Is(err, errUnreachable) || errors.Is(err, errNoAnswer)
}

// keepAdding stores an invite to try again in the background and returns ErrWaiting, or why it can't be kept.
func (n *Node) keepAdding(ctx context.Context, uri, name string, inv *invite.Invite) error {
	if inv.Expired(time.Now()) {
		return userErr("invite expired")
	}
	if err := n.store.PutAdding(ctx, store.Adding{URI: uri, Name: name}); err != nil {
		return err
	}
	slog.Info("adding a contact: inviter not reachable yet, trying again in the background")
	n.wakeAdding()
	n.wakeOnion() // needOnion says yes now: the inviter may be reachable only through tor
	n.emitAdding()
	return ErrWaiting
}

// stopAdding forgets a kept invite from this inviter, if there is one.
func (n *Node) stopAdding(pub []byte) {
	if dropped, err := n.store.DropAdding(n.life, pub); err != nil {
		slog.Debug("adding: drop", "err", err)
	} else if dropped {
		n.emitAdding()
	}
}

// CancelAdding stops trying an invite from the contact with this short ID (contact.cancel).
func (n *Node) CancelAdding(short string) ([]map[string]any, error) {
	for _, a := range n.store.Adding() {
		if inv, err := a.Invite(); err == nil && shortOf(inv.Pub) == short {
			n.stopAdding(inv.Pub)
			return n.Adding(), nil
		}
	}
	return nil, userErr("no such invite is waiting")
}

// Adding is the API view of the invites the node keeps trying (contact.pending). No URI: it holds the secret.
func (n *Node) Adding() []map[string]any {
	out := []map[string]any{}
	for _, a := range n.store.Adding() {
		inv, err := a.Invite()
		if err != nil {
			continue
		}
		out = append(out, map[string]any{
			"short": shortOf(inv.Pub), "name": a.Name, "since_ms": a.SinceMS, "expires_ms": int64(inv.Exp) * 1000, //nolint:gosec // seconds since 1970 fit
		})
	}
	return out
}

func (n *Node) emitAdding() { n.events.emit("contact.pending", Event{"pending": n.Adding()}) }

func shortOf(pub []byte) string {
	id, _ := identity.NodeIDOf(pub) //nolint:errcheck // invite.Parse checked the key's length
	return identity.Short(id)
}

func (n *Node) wakeAdding() {
	select {
	case n.addingWake <- struct{}{}:
	default:
	}
}

func (n *Node) wakeOnion() {
	if n.onionWake == nil {
		return
	}
	select {
	case n.onionWake <- struct{}{}:
	default:
	}
}

// beginAdding marks a redeem with this inviter as running; false if one already is.
func (n *Node) beginAdding(pub []byte) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.addingNow[string(pub)] {
		return false
	}
	n.addingNow[string(pub)] = true
	return true
}

func (n *Node) endAdding(pub []byte) {
	n.mu.Lock()
	defer n.mu.Unlock()
	delete(n.addingNow, string(pub))
}

// runAdding tries the kept invites again, one at a time, each after a pause that doubles up to addRetryMax, until
// it is redeemed, rejected or expired.
func (n *Node) runAdding(ctx context.Context) {
	type retry struct {
		at   time.Time
		wait time.Duration
	}
	next := map[string]retry{}
	for {
		soonest := addRetryMax
		now := time.Now()
		for _, a := range n.store.Adding() {
			if ctx.Err() != nil {
				return
			}
			inv, err := a.Invite()
			if err != nil { // PutAdding parsed it: not reached
				continue
			}
			if inv.Expired(now) {
				n.stopAdding(inv.Pub)
				delete(next, string(inv.Pub))
				slog.Info("adding a contact: the invite expired before the inviter answered")
				n.events.emit("contact.add_failed", Event{"short": shortOf(inv.Pub), "name": a.Name, "error": "invite expired"})
				continue
			}
			key := string(inv.Pub)
			r := next[key]
			if now.Before(r.at) {
				soonest = min(soonest, r.at.Sub(now))
				continue
			}
			if !n.beginAdding(inv.Pub) {
				continue
			}
			_, err = n.redeem(ctx, inv, a.Name, true)
			n.endAdding(inv.Pub)
			switch {
			case err == nil:
				slog.Info("adding a contact: the inviter answered")
				n.stopAdding(inv.Pub)
				delete(next, key)
			case mayAnswerLater(err):
				r.wait = min(max(2*r.wait, cmp.Or(n.cfg.addRetry, addRetryFirst)), addRetryMax)
				r.at = time.Now().Add(r.wait)
				next[key] = r
				soonest = min(soonest, r.wait)
			default:
				slog.Info("adding a contact: the inviter turned the invite down (used or expired)")
				n.stopAdding(inv.Pub)
				delete(next, key)
				n.events.emit("contact.add_failed", Event{"short": shortOf(inv.Pub), "name": a.Name, "error": userMessage(err)})
			}
			now = time.Now()
		}
		select {
		case <-ctx.Done():
			return
		case <-n.addingWake:
		case <-time.After(soonest):
		}
	}
}

// userMessage is an ErrUser's text without the "node: " prefix.
func userMessage(err error) string {
	if !errors.Is(err, ErrUser) {
		return "internal error"
	}
	msg := err.Error()
	return msg[min(len(msg), len("node: ")):]
}

// openInvite opens the contact stream to an inviter. With an onion address among the hints, tor reaches the onion
// service first under a time of its own (p2p.Onion.Warm): the swarm gives one address 15 s, often too little for a
// first connection to an onion service. Meanwhile the other addresses are tried as usual.
func (n *Node) openInvite(ctx context.Context, inv *invite.Invite, patient bool) (stream, error) {
	var onions []ma.Multiaddr
	if n.onion != nil {
		if pid, err := p2p.PeerIDFromPub(inv.Pub); err == nil {
			if addrs, err := p2p.AddrsFor(pid, inv.Hints); err == nil {
				onions = slices.DeleteFunc(addrs, func(a ma.Multiaddr) bool { return !p2p.IsOnion(a) })
			}
		}
	}
	if len(onions) == 0 {
		return n.open(ctx, inv.Pub, inv.Hints, p2p.ProtoContact)
	}
	if patient {
		n.awaitOnion(ctx, onionStartWait)
	}
	reach := onionReachQuick
	if patient {
		reach = onionReachPatient
	}
	warmed := make(chan error, 1)
	wctx, cancel := context.WithTimeout(ctx, reach)
	defer cancel()
	go func() { warmed <- n.onion.Warm(wctx, onions[0]) }()
	direct := slices.DeleteFunc(slices.Clone(inv.Hints), func(h string) bool { return isOnionHint(h) })
	if len(direct) > 0 {
		if s, err := n.open(ctx, inv.Pub, direct, p2p.ProtoContact); err == nil {
			return s, nil
		}
	}
	if err := <-warmed; err != nil {
		slog.Info("adding a contact: the inviter's onion service did not answer", "why", onionWhy(err))
		return nil, errUnreachable
	}
	s, err := n.open(ctx, inv.Pub, inv.Hints, p2p.ProtoContact)
	if errors.As(err, new(sec.ErrPeerIDMismatch)) {
		// Tor reached the onion service, and a different key answered: not the Beluga that made the invite.
		slog.Info("adding a contact: the inviter's onion address answered as a different Beluga")
	}
	return s, err
}

func isOnionHint(h string) bool {
	a, err := ma.NewMultiaddr(h)
	return err == nil && p2p.IsOnion(a)
}

// onionWhy names a failure to reach an onion service without its details, which may name the address.
func onionWhy(err error) string {
	switch {
	case errors.Is(err, p2p.ErrNoOnion):
		return "tor is not running"
	case errors.Is(err, context.DeadlineExceeded):
		return "timed out"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	}
	if se := (*onion.SocksError)(nil); errors.As(err, &se) {
		return se.Reason()
	}
	return "tor could not reach it"
}

// awaitOnion wakes this node's tor and waits up to d for its route.
func (n *Node) awaitOnion(ctx context.Context, d time.Duration) {
	if n.onion == nil || n.onion.Up() {
		return
	}
	n.wakeOnion()
	ctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	for !n.onion.Up() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(200 * time.Millisecond):
		}
	}
}
