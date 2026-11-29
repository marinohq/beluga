package node

import (
	"encoding/hex"
	"sync"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/filex"
	"github.com/marinohq/beluga/beluga-go/internal/identity"
	"github.com/marinohq/beluga/beluga-go/internal/wire"
)

// Incoming transfer limits (research V4): a contact cannot fill the disk by opening many file streams at once.
const (
	maxIncomingPerContact = 2
	maxIncomingTotal      = 8
	// Offers that wait for the user hold no transfer slot, but there are only so many of them.
	maxOffersPerContact = 4
	maxOffersTotal      = 16
	// diskReserve is left free on the downloads volume after an accepted file, so the node's own data has room.
	diskReserve = 256 << 20
	// chatDiskReserve is left free on the data volume by incoming messages: files stop first, then chat.
	chatDiskReserve = 64 << 20
)

// acceptedWait is how long a file that the user accepted waits for a free transfer slot.
const acceptedWait = 2 * time.Minute

// slotWait is how long an offer waits for a free transfer slot before it is told to come back. A sender that starts its next
// file the moment the last one is confirmed can arrive before the receiver has released that slot (the slot is freed
// after FILE_DONE is sent); on a slow machine that window is real, and waiting briefly turns a refusal into a queue.
const slotWait = 5 * time.Second

// admitTransfer reserves an incoming transfer slot for pub, waiting up to slotWait for one to free up. The caller
// must call release when the transfer ends.
func (n *Node) admitTransfer(pub []byte) (release func(), ok bool) {
	return n.admitWithin(pub, slotWait)
}

func (n *Node) admitWithin(pub []byte, wait time.Duration) (release func(), ok bool) {
	deadline := time.Now().Add(wait)
	for {
		if release, ok := n.tryAdmit(pub); ok {
			return release, true
		}
		if time.Now().After(deadline) {
			return nil, false
		}
		select {
		case <-time.After(50 * time.Millisecond):
		case <-n.lifeDone():
			return nil, false
		}
	}
}

func (n *Node) lifeDone() <-chan struct{} {
	if n.life == nil {
		return nil
	}
	return n.life.Done()
}

func (n *Node) tryAdmit(pub []byte) (release func(), ok bool) {
	k := hex.EncodeToString(pub)
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.incoming[k] >= maxIncomingPerContact || n.incomingTotal >= maxIncomingTotal {
		return nil, false
	}
	n.incoming[k]++
	n.incomingTotal++
	var once sync.Once
	return func() {
		once.Do(func() {
			n.mu.Lock()
			defer n.mu.Unlock()
			n.incoming[k]--
			if n.incoming[k] == 0 {
				delete(n.incoming, k)
			}
			n.incomingTotal--
		})
	}, true
}

// admitOffer reserves a place among the offers that wait for the user's answer.
func (n *Node) admitOffer(pub []byte) (release func(), ok bool) {
	k := hex.EncodeToString(pub)
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.openOffers[k] >= maxOffersPerContact || n.openOffersTotal >= maxOffersTotal {
		return nil, false
	}
	n.openOffers[k]++
	n.openOffersTotal++
	return func() {
		n.mu.Lock()
		defer n.mu.Unlock()
		n.openOffersTotal--
		if n.openOffers[k]--; n.openOffers[k] == 0 {
			delete(n.openOffers, k)
		}
	}, true
}

// Chat budget per contact (QA M4): a backlog of tens of thousands of ordinary messages passes at once, a flood stops
// after 16 MiB and then trickles. Messages above it are not acknowledged, so they wait on the sender's side.
const (
	chatBurst = 16 << 20 // bytes
	chatRate  = 32 << 10 // bytes per second
	chatRow   = 256      // what a message costs besides its text
)

// chatBudgets are the chat budgets by contact.
type chatBudgets struct {
	mu    sync.Mutex
	burst float64
	rate  float64
	by    map[string]*bucket // guarded by mu
}

// set changes the limits and forgets what was used (start, tests).
func (c *chatBudgets) set(burst, rate float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.burst, c.rate, c.by = burst, rate, map[string]*bucket{}
}

func (c *chatBudgets) allow(pub []byte, size int, now time.Time) bool {
	c.mu.Lock()
	b, ok := c.by[string(pub)]
	if !ok {
		b = &bucket{tokens: c.burst, rate: c.rate, burst: c.burst}
		c.by[string(pub)] = b
	}
	c.mu.Unlock()
	return b.take(now, float64(size+chatRow))
}

// forget drops a removed contact's budget.
func (c *chatBudgets) forget(pub []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.by, string(pub))
}

// bucket is a small token bucket. It limits contact-protocol streams from peers that are not contacts (research
// V6): each one may redeem an invite and write the store, so strangers share one budget. libp2p's resource manager
// already bounds connections and handshakes.
type bucket struct {
	mu     sync.Mutex
	tokens float64
	last   time.Time
	rate   float64 // tokens per second
	burst  float64
}

func newBucket(perMinute, burst int) *bucket {
	return &bucket{tokens: float64(burst), rate: float64(perMinute) / 60, burst: float64(burst)}
}

func (b *bucket) allow(now time.Time) bool { return b.take(now, 1) }

func (b *bucket) take(now time.Time, n float64) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.last.IsZero() {
		b.tokens = min(b.burst, b.tokens+now.Sub(b.last).Seconds()*b.rate)
	}
	b.last = now
	if b.tokens < n {
		return false
	}
	b.tokens -= n
	return true
}

// Stranger budget for the contact protocol: enough for a burst of friends redeeming invites at once.
const (
	strangerPerMinute = 30
	strangerBurst     = 10
)

// askUser announces a large incoming file (file.offer) and waits for AcceptFile, at most filex.AcceptTimeout. The
// stream's deadline is held open meanwhile, since the sender waits as long (spec §5.3).
func (n *Node) askUser(s stream, tid string, pub []byte, offer *wire.FileOffer) bool {
	answer := make(chan bool, 1)
	n.mu.Lock()
	n.offers[tid] = answer
	n.mu.Unlock()
	defer func() {
		n.mu.Lock()
		delete(n.offers, tid)
		n.mu.Unlock()
	}()
	s.WaitDeadline(filex.AcceptTimeout + streamTimeout)
	defer s.ExtendDeadline()
	nid, _ := identity.NodeIDOf(pub) //nolint:errcheck // pub came from a verified peer ID
	ev := Event{"transfer": tid, "contact": identity.Short(nid), "name": offer.Name, "size": offer.Size}
	if c, ok := n.store.Get(pub); ok {
		ev["from"] = c.Name
	}
	n.events.emit("file.offer", ev)
	t := time.NewTimer(filex.AcceptTimeout)
	defer t.Stop()
	select {
	case ok := <-answer:
		return ok
	case <-t.C:
		return false
	case <-n.life.Done():
		return false
	}
}

// AcceptFile answers a file.offer event.
func (n *Node) AcceptFile(tid string, accept bool) (map[string]any, error) {
	n.mu.Lock()
	answer, ok := n.offers[tid]
	n.mu.Unlock()
	if !ok {
		return nil, userErr("no such offer waiting")
	}
	select {
	case answer <- accept:
	default:
		return nil, userErr("that offer was already answered")
	}
	return map[string]any{"transfer": tid, "accept": accept}, nil
}
