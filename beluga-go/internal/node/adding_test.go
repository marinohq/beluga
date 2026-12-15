package node

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/discovery/invite"
	"github.com/marinohq/beluga/beluga-go/internal/onion"
	"github.com/marinohq/beluga/beluga-go/internal/p2p"
	"github.com/marinohq/beluga/beluga-go/internal/store"
)

// fakeOnions stands in for tor and the onion services of the nodes in a test: an onion ID maps to the node's local
// listener. down makes tor fail to reach a service that many more times (inviter offline, descriptor not published).
type fakeOnions struct {
	mu    sync.Mutex
	addrs map[string]string
	down  int
	dials int
}

// onionNode starts a node with an onion route from f, its onion address listening, as if tor were up.
func onionNode(t *testing.T, f *fakeOnions, cfg Config) *Node {
	t.Helper()
	cfg.DataDir, cfg.Listen = t.TempDir(), loopback
	cfg.Tor = filepath.Join(t.TempDir(), "no-tor") // the transport is built; this tor never starts
	n, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = n.Close() })
	var lc net.ListenConfig
	l, err := lc.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 35)
	_, _ = rand.Read(b)
	b[34] = 3
	id := strings.ToLower(base32.StdEncoding.EncodeToString(b))
	f.mu.Lock()
	f.addrs[id] = l.Addr().String()
	f.mu.Unlock()
	n.onion.SetRoute(&p2p.OnionRoute{ID: id, Listener: l, Dial: func(ctx context.Context, to string, _ int) (net.Conn, error) {
		f.mu.Lock()
		f.dials++
		addr, down := f.addrs[to], f.down > 0
		if down {
			f.down--
		}
		f.mu.Unlock()
		if down || addr == "" {
			return nil, errors.New("fake tor: no route")
		}
		var d net.Dialer
		return d.DialContext(ctx, "tcp", addr)
	}})
	addr, err := p2p.OnionAddr(id, p2p.OnionPort)
	if err != nil {
		t.Fatal(err)
	}
	if err := n.host.Network().Listen(addr); err != nil {
		t.Fatal(err)
	}
	n.onionReady.Store(true)
	return n
}

// onionInvite is an invite from n whose only address is its onion one.
func onionInvite(t *testing.T, n *Node, ttl time.Duration) (string, *invite.Invite) {
	t.Helper()
	uri, err := n.CreateInvite(ttl)
	if err != nil {
		t.Fatal(err)
	}
	inv, err := invite.Parse(uri)
	if err != nil {
		t.Fatal(err)
	}
	inv.Hints = slices.DeleteFunc(inv.Hints, func(h string) bool { return !strings.HasPrefix(h, "/onion3/") })
	if len(inv.Hints) == 0 {
		t.Fatal("no onion address in the invite")
	}
	only, err := inv.URI()
	if err != nil {
		t.Fatal(err)
	}
	return only, inv
}

// An inviter reachable only through tor, and not at first: contact.add says the node keeps trying, and it does,
// until the two are contacts. The kept invite is gone then.
func TestAddContactKeepsTrying(t *testing.T) {
	t.Parallel()
	f := &fakeOnions{addrs: map[string]string{}}
	a := onionNode(t, f, Config{})
	b := onionNode(t, f, Config{addRetry: 50 * time.Millisecond})
	uri, inv := onionInvite(t, a, time.Hour)
	events, unsubscribe := b.Subscribe()
	defer unsubscribe()
	f.mu.Lock()
	f.down = 3
	f.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := b.AddContact(ctx, uri, "alice"); !errors.Is(err, ErrWaiting) {
		t.Fatalf("AddContact: %v, want ErrWaiting", err)
	}
	ev := waitEvent(t, events, "contact.pending")
	if p, _ := ev["pending"].([]map[string]any); len(p) != 1 || p[0]["name"] != "alice" || p[0]["short"] != shortOf(inv.Pub) {
		t.Fatalf("pending event %v", ev)
	}
	if strings.Contains(strings.Join(func() []string {
		var s []string
		for _, p := range b.Adding() {
			for _, v := range p {
				if str, ok := v.(string); ok {
					s = append(s, str)
				}
			}
		}
		return s
	}(), " "), "beluga://") {
		t.Fatal("the API view of a kept invite shows the invite")
	}
	added := waitEvent(t, events, "contact.added")
	if c, _ := added["contact"].(map[string]any); c["name"] != "alice" {
		t.Fatalf("added %v", added)
	}
	if !b.store.IsContact(inv.Pub) || !a.store.IsContact(b.id.PublicKey()) {
		t.Fatal("not contacts on both sides")
	}
	for deadline := time.Now().Add(5 * time.Second); len(b.Adding()) > 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("still kept: %v", b.Adding())
		}
	}
	// A second contact.add of the same invite by the same Beluga is answered again (the inviter keeps who used it),
	// and keeps nothing.
	if _, err := b.AddContact(ctx, uri, ""); err != nil {
		t.Fatalf("used invite, same Beluga: %v", err)
	}
	if len(b.Adding()) != 0 {
		t.Fatal("a used invite was kept")
	}
}

// A kept invite that expires before the inviter answers is dropped, with contact.add_failed; contact.cancel drops
// one at once.
func TestAddContactGivesUp(t *testing.T) {
	t.Parallel()
	f := &fakeOnions{addrs: map[string]string{}, down: 1 << 30}
	a := onionNode(t, f, Config{})
	a2 := onionNode(t, f, Config{})
	b := onionNode(t, f, Config{addRetry: 50 * time.Millisecond})
	events, unsubscribe := b.Subscribe()
	defer unsubscribe()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	short, _ := onionInvite(t, a, 2*time.Second)
	if _, err := b.AddContact(ctx, short, ""); !errors.Is(err, ErrWaiting) {
		t.Fatalf("AddContact: %v", err)
	}
	failed := waitEvent(t, events, "contact.add_failed")
	if failed["error"] != "invite expired" {
		t.Fatalf("failed %v", failed)
	}

	uri, inv := onionInvite(t, a2, time.Hour)
	if _, err := b.AddContact(ctx, uri, "bob"); !errors.Is(err, ErrWaiting) {
		t.Fatalf("AddContact: %v", err)
	}
	if len(b.Adding()) != 1 {
		t.Fatalf("kept %v", b.Adding())
	}
	if _, err := b.CancelAdding("nobody"); err == nil {
		t.Fatal("cancelled an invite that isn't kept")
	}
	if left, err := b.CancelAdding(shortOf(inv.Pub)); err != nil || len(left) != 0 {
		t.Fatalf("cancel: %v %v", left, err)
	}
}

// Kept invites survive a restart, and a node that runs tor only when needed wants it while it keeps one.
func TestAddingKeptAndNeedsTor(t *testing.T) {
	t.Parallel()
	inviter := newNode(t)
	uri, err := inviter.CreateInvite(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	n, err := New(Config{DataDir: dir, Listen: loopback, OnionWhenNeeded: true})
	if err != nil {
		t.Fatal(err)
	}
	n.mu.Lock()
	n.relays.held[n.host.ID()] = reservation{circuit: []string{"/ip4/203.0.113.1/tcp/7401/p2p/" + n.host.ID().String() + "/p2p-circuit"}}
	n.mu.Unlock()
	if n.needOnion() {
		t.Fatal("tor wanted with a relay and nothing kept")
	}
	if err := n.store.PutAdding(context.Background(), store.Adding{URI: uri, Name: "carol"}); err != nil {
		t.Fatal(err)
	}
	if !n.needOnion() {
		t.Fatal("tor not wanted while an invite is kept")
	}
	_ = inviter.Close() // the background tries fail from here on
	if err := n.Close(); err != nil {
		t.Fatal(err)
	}
	n, err = New(Config{DataDir: dir, Listen: loopback})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = n.Close() }()
	if p := n.Adding(); len(p) != 1 || p[0]["name"] != "carol" {
		t.Fatalf("after restart: %v", p)
	}
}

// onionWhy says why tor couldn't reach an inviter, with tor's own reason when it gave one, and never the address.
func TestOnionWhy(t *testing.T) {
	t.Parallel()
	for err, want := range map[error]string{
		p2p.ErrNoOnion: "tor is not running",
		fmt.Errorf("dial: %w", context.DeadlineExceeded):      "timed out",
		fmt.Errorf("dial: %w", &onion.SocksError{Code: 0xF2}): "published but nobody answers",
		fmt.Errorf("dial: %w", &onion.SocksError{Code: 0xF0}): "isn't published",
		errors.New("something else"):                          "tor could not reach it",
	} {
		if got := onionWhy(err); !strings.Contains(got, want) {
			t.Errorf("%v: %q, want %q", err, got, want)
		}
	}
}
