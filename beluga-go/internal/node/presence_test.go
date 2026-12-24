package node

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p/core/peer"
	ma "github.com/multiformats/go-multiaddr"
)

func TestPresenceFollowsConnections(t *testing.T) {
	t.Parallel()
	a, b := newNode(t), newNode(t)
	befriend(t, a, b) // b knows a as "alice"
	ca, err := b.find("alice")
	if err != nil {
		t.Fatal(err)
	}
	if v := b.View(ca); v["online"] != true || v["route"] != routeDirect {
		t.Fatalf("alice right after redeeming her invite: online %v, route %v", v["online"], v["route"])
	}
	events, cancel := a.Subscribe()
	defer cancel()
	short := identityShort(b)
	_ = b.Close()
	var seen []any
	deadline := time.After(noticed())
	for {
		select {
		case ev := <-events:
			seen = append(seen, ev["type"])
			if ev["type"] == "contact.presence" && ev["contact"] == short && ev["online"] == false {
				cb, _ := a.find(short)
				if v := a.View(cb); v["online"] != false || v["route"] != nil || ev["route"] != nil {
					t.Fatalf("offline, but the view says online %v, route %v, and the event %v", v["online"], v["route"], ev["route"])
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
	p := &presence{n: n, last: map[peer.ID]string{}}
	asked, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{}, 2)
	go func() {
		p.record("bob", "bob", func() string {
			close(asked)
			<-release // held up here, with what it learned
			return routeDirect
		})
		done <- struct{}{}
	}()
	<-asked
	go func() {
		p.record("bob", "bob", func() string { return "" })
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
	if last != false || p.last["bob"] != "" {
		t.Fatalf("last announced %v, recorded route %q", last, p.last["bob"])
	}
}

func TestPresenceOnlineEventOnReconnect(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, b := newNode(t), newNode(t)
	befriend(t, a, b)
	disconnect(t, a, b)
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
	timeout := time.After(patience)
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

func TestRouteOf(t *testing.T) {
	t.Parallel()
	const (
		id    = "12D3KooWEChVMMMzV8acJ53mJHrw1pQ27UAGkCxWXLbutbvSwEFo"
		tcp   = "/ip4/192.0.2.1/tcp/4001"
		quic  = "/ip6/2001:db8::1/udp/4001/quic-v1"
		onion = "/onion3/vww6ybal4bd7szmgncyruucpgfkqahzddi37ktceo3ah7ngmcopnpyyd:4001"
	)
	relay := tcp + "/p2p/" + id + "/p2p-circuit"
	for _, c := range []struct {
		addrs []string
		want  string
	}{
		{nil, ""},
		{[]string{tcp}, routeDirect},
		{[]string{relay}, routeRelay},
		{[]string{onion}, routeTor},
		{[]string{onion + "/p2p/" + id + "/p2p-circuit"}, routeRelay},
		{[]string{relay, quic}, routeDirect},
		{[]string{onion, relay}, routeRelay},
		{[]string{relay, onion}, routeRelay},
		{[]string{onion, tcp}, routeDirect},
	} {
		var addrs []ma.Multiaddr
		for _, a := range c.addrs {
			addrs = append(addrs, ma.StringCast(a))
		}
		if got := routeOf(addrs); got != c.want {
			t.Errorf("%v: %q, want %q", c.addrs, got, c.want)
		}
	}
}

// A better route is told while the contact stays online, but not as if it came online again; the same one is no news.
func TestPresenceTellsOfANewRoute(t *testing.T) {
	t.Parallel()
	n := &Node{}
	events, cancel := n.Subscribe()
	defer cancel()
	p := &presence{n: n, last: map[peer.ID]string{}}
	for _, r := range []string{routeTor, routeTor, routeDirect, ""} {
		p.record("bob", "bob", func() string { return r })
	}
	var got []any
	for len(events) > 0 {
		ev := <-events
		got = append(got, ev["type"], ev["online"], ev["route"])
	}
	if want := []any{
		"contact.presence", true, routeTor, "contact.route", nil, routeDirect, "contact.presence", false, nil,
	}; !slices.Equal(got, want) {
		t.Fatalf("announced %v, want %v", got, want)
	}
}

// Over Tor the view says so on both sides, also on the one that was dialled.
func TestRouteOverTor(t *testing.T) {
	t.Parallel()
	f := &fakeOnions{addrs: map[string]string{}}
	a, b := onionNode(t, f, Config{}), onionNode(t, f, Config{})
	uri, _ := onionInvite(t, a, time.Hour)
	if _, err := b.AddContact(t.Context(), uri, "alice"); err != nil {
		t.Fatal(err)
	}
	for _, n := range []*Node{a, b} {
		c := n.store.Contacts()[0]
		if v := n.View(c); v["online"] != true || v["route"] != routeTor {
			t.Errorf("online %v, route %v, want tor", v["online"], v["route"])
		}
	}
}
