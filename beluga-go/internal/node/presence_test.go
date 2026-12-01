package node

import (
	"context"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p/core/peer"
)

func TestPresenceFollowsConnections(t *testing.T) {
	t.Parallel()
	a, b := newNode(t), newNode(t)
	befriend(t, a, b) // b knows a as "alice"
	ca, err := b.find("alice")
	if err != nil {
		t.Fatal(err)
	}
	if b.View(ca)["online"] != true {
		t.Fatal("alice not online right after redeeming her invite")
	}
	events, cancel := a.Subscribe()
	defer cancel()
	short := identityShort(b)
	_ = b.Close()
	var seen []any
	deadline := time.After(10 * time.Second)
	for {
		select {
		case ev := <-events:
			seen = append(seen, ev["type"])
			if ev["type"] == "contact.presence" && ev["contact"] == short && ev["online"] == false {
				cb, _ := a.find(short)
				if a.View(cb)["online"] != false {
					t.Fatal("view still says online")
				}
				return
			}
		case <-deadline:
			cb, _ := a.find(short)
			t.Fatalf("no offline presence event; online now: %v, events: %v, connections: %v",
				a.View(cb)["online"], seen, a.host.Network().ConnsToPeer(b.host.ID()))
		}
	}
}

// An update that learned of the connection before it closed, and is held up, doesn't put the contact back online.
func TestPresenceOlderUpdateDoesNotWin(t *testing.T) {
	t.Parallel()
	n := &Node{}
	events, cancel := n.Subscribe()
	defer cancel()
	p := &presence{n: n, last: map[peer.ID]bool{}}
	asked, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{}, 2)
	go func() {
		p.record("bob", "bob", func() bool {
			close(asked)
			<-release // held up here, with what it learned
			return true
		})
		done <- struct{}{}
	}()
	<-asked
	go func() {
		p.record("bob", "bob", func() bool { return false })
		done <- struct{}{}
	}()
	time.Sleep(50 * time.Millisecond) // time enough to overtake, if it could
	close(release)
	<-done
	<-done
	var last any
	for len(events) > 0 {
		last = (<-events)["online"]
	}
	if last != false || p.last["bob"] {
		t.Fatalf("last announced %v, recorded online %v", last, p.last["bob"])
	}
}

func TestPresenceOnlineEventOnReconnect(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, b := newNode(t), newNode(t)
	befriend(t, a, b)
	pid := b.host.ID()
	_ = a.host.Network().ClosePeer(pid)
	time.Sleep(200 * time.Millisecond)
	events, cancel := a.Subscribe()
	defer cancel()
	if _, err := b.SendChat(ctx, "alice", "back again"); err != nil {
		t.Fatal(err)
	}
	waitEventMatch(t, events, func(ev Event) bool {
		return ev["type"] == "contact.presence" && ev["online"] == true
	})
}

func waitEventMatch(t *testing.T, ch <-chan Event, ok func(Event) bool) {
	t.Helper()
	timeout := time.After(10 * time.Second)
	for {
		select {
		case ev := <-ch:
			if ok(ev) {
				return
			}
		case <-timeout:
			t.Fatal("event never came")
		}
	}
}
