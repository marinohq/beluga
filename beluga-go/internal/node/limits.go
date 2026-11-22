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
	// diskReserve is left free on the downloads volume after an accepted file, so the node's own data has room.
	diskReserve = 256 << 20
)

// slotWait is how long an offer waits for a free transfer slot before it is declined. A sender that starts its next
// file the moment the last one is confirmed can arrive before the receiver has released that slot (the slot is freed
// after FILE_DONE is sent); on a slow machine that window is real, and waiting briefly turns a refusal into a queue.
const slotWait = 5 * time.Second

// admitTransfer reserves an incoming transfer slot for pub, waiting up to slotWait for one to free up. The caller
// must call release when the transfer ends.
func (n *Node) admitTransfer(pub []byte) (release func(), ok bool) {
	deadline := time.Now().Add(slotWait)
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

func (b *bucket) allow(now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.last.IsZero() {
		b.tokens = min(b.burst, b.tokens+now.Sub(b.last).Seconds()*b.rate)
	}
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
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
