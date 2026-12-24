package node

import (
	"context"
	"encoding/hex"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/filex"
	"github.com/marinohq/beluga/beluga-go/internal/store"
	"github.com/marinohq/beluga/beluga-go/internal/wire"
)

// A received file whose sender may not know that it arrived is offered again later, and to the protocol that looks like
// a user sending the same file twice. So each one is remembered in the store with its item, before FILE_DONE goes out,
// and forgotten when the sender then closes the stream in good order, which it does once it has recorded the delivery.
// What is left (the sender or this node broke off in between) is answered without a second copy when it is offered
// again; after a clean end the same file is a new one. The file's path is noted even before the file gets there, so one
// that was saved when the node ended, and not recorded, is recorded when it is offered again.

// goodbyeWait is how long the sender may take to close the stream after FILE_DONE.
const goodbyeWait = streamTimeout

// goodbyes are the files of which it isn't known yet whether the sender heard FILE_DONE. A file that is offered again
// right after a clean end may get here before that end.
type goodbyes struct {
	mu   sync.Mutex
	open map[string]chan struct{} // guarded by mu; by contact and file
}

func goodbyeKey(pub []byte, o *wire.FileOffer) string {
	return fmt.Sprintf("%s %x %d %s", hex.EncodeToString(pub), o.BLAKE3, o.Size, o.Name)
}

// begin marks a file as one whose end is awaited; the returned function ends that.
func (g *goodbyes) begin(key string) func() {
	ch := make(chan struct{})
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.open == nil {
		g.open = map[string]chan struct{}{}
	}
	g.open[key] = ch
	var once sync.Once
	return func() {
		once.Do(func() {
			g.mu.Lock()
			defer g.mu.Unlock()
			if g.open[key] == ch {
				delete(g.open, key)
			}
			close(ch)
		})
	}
}

// wait returns when no end of this file is awaited any more.
func (g *goodbyes) wait(ctx context.Context, key string) {
	for {
		g.mu.Lock()
		ch := g.open[key]
		g.mu.Unlock()
		if ch == nil {
			return
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return
		}
	}
}

func offered(o *wire.FileOffer) store.Offered {
	return store.Offered{Name: o.Name, Size: o.Size, BLAKE3: o.BLAKE3}
}

// alreadyHere answers o without a second copy if it is a file that is remembered (above) and still on disk as it was
// received. It reports whether it did.
func (n *Node) alreadyHere(s stream, pub []byte, o *wire.FileOffer, media *wire.Media) (bool, error) {
	key := goodbyeKey(pub, o)
	s.WaitDeadline(2*goodbyeWait + streamTimeout)
	n.goodbyes.wait(n.life, key)
	f, ok, err := n.store.Unheard(n.life, pub, offered(o), time.Now())
	if err == nil && ok && f.Unrecorded { // being saved right now, or this node ended while it was: which one?
		n.goodbyes.wait(n.life, key)
		f, ok, err = n.store.Unheard(n.life, pub, offered(o), time.Now())
	}
	if err != nil || !ok {
		s.ExtendDeadline()
		return false, err
	}
	release, ok := n.admitWithin(pub, slotWait) // reading the file costs as much as receiving it
	if !ok {
		return false, fmt.Errorf("%w: too many transfers at once", filex.ErrBusy)
	}
	s.WaitDeadline(filex.AcceptTimeout)
	same := filex.Matches(f.Path, o)
	release()
	s.ExtendDeadline()
	if !same { // the user deleted, moved or changed it: it has to come again
		if f.Unrecorded {
			filex.DropPlaceholder(f.Path)
		}
		return false, n.store.Heard(n.life, f)
	}
	if f.Unrecorded { // the node ended between saving and recording it
		var item store.Message
		if item, f, err = n.recordFile(pub, o, media, randHex(8), f.Path); err != nil {
			return false, err
		}
		n.partials(pub).Drop(o) // the file isn't there any more
		n.announceFile(pub, item)
	}
	end := n.goodbyes.begin(key)
	defer end()
	bye := filex.ListenForClose(s)
	if err := filex.AlreadyHave(s, o); err != nil {
		return true, err
	}
	n.goodbye(s, bye, f)
	return true, nil
}

// goodbye waits for the sender to close the stream after FILE_DONE, and forgets the file if it does.
func (n *Node) goodbye(s stream, bye *filex.Goodbye, f store.ReceivedFile) {
	s.WaitDeadline(goodbyeWait)
	if !bye.Heard(n.life, goodbyeWait) {
		slog.Debug("the sender may not know that its file arrived")
		return
	}
	if err := n.store.Heard(n.life, f); err != nil {
		slog.Debug("could not forget a received file", "err", err)
	}
}
