package mobile

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

type events chan string

func (e events) OnEvent(ev string) { e <- ev }

// Two in-app nodes on loopback: invite, add, chat, all through Call, with events through the Listener.
func TestTwoNodesThroughCall(t *testing.T) {
	listen = []string{"/ip4/127.0.0.1/tcp/0"}
	start := func() *Node {
		dir, err := os.MkdirTemp("", "bgm") // short: no socket here, but keep paths small like the app's
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(dir) })
		n, err := Start(dir, dir+"/dl", "test passphrase", "")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = n.Close() })
		return n
	}
	a, b := start(), start()
	if _, err := a.Call("profile.set", `{"name":"Ana"}`); err != nil {
		t.Fatal(err)
	}
	evs := make(events, 64)
	a.SetListener(evs)

	res, err := a.Call("invite.create", "")
	if err != nil {
		t.Fatal(err)
	}
	var inv struct{ URI string }
	if err := json.Unmarshal([]byte(res), &inv); err != nil || !strings.HasPrefix(inv.URI, "beluga://") {
		t.Fatalf("invite: %s %v", res, err)
	}
	p, _ := json.Marshal(map[string]string{"uri": inv.URI})
	if res, err = b.Call("contact.add", string(p)); err != nil || !strings.Contains(res, `"name":"Ana"`) {
		t.Fatalf("add: %s %v", res, err)
	}
	if res, err = b.Call("chat.send", `{"contact":"Ana","text":"from the phone"}`); err != nil || !strings.Contains(res, `"delivered"`) {
		t.Fatalf("send: %s %v", res, err)
	}
	deadline := time.After(10 * time.Second)
	for {
		select {
		case ev := <-evs:
			if strings.Contains(ev, `"chat.message"`) {
				if !strings.Contains(ev, "from the phone") {
					t.Fatalf("event: %s", ev)
				}
				if _, err := b.Call("chat.send", `{"contact":"nobody","text":"x"}`); err == nil || err.Error() != `1 no contact "nobody"` {
					t.Fatalf("error: %v", err)
				}
				if png, err := QRCode(inv.URI); err != nil || len(png) < 100 {
					t.Fatalf("qr: %v", err)
				}
				return
			}
		case <-deadline:
			t.Fatal("no chat.message event")
		}
	}
}

// The phone's addresses from Android go in its invites, which otherwise would hold only loopback there.
func TestSetLocalAddrs(t *testing.T) {
	old := listen
	listen = []string{"/ip4/0.0.0.0/tcp/0"}
	t.Cleanup(func() { listen = old })
	dir, err := os.MkdirTemp("", "bgm")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	n, err := Start(dir, dir+"/dl", "test passphrase", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = n.Close() })
	n.SetLocalAddrs("192.0.2.7\nnot an address\nfe80::1%wlan0\n")
	res, err := n.Call("node.info", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res, "/ip4/192.0.2.7/tcp/") {
		t.Fatalf("the phone's address isn't in its hints: %s", res)
	}
	if strings.Contains(res, "fe80::1") {
		t.Fatalf("a link-local address went in: %s", res)
	}
}
