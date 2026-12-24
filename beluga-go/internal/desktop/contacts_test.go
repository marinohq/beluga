package desktop

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/marinohq/beluga/beluga-go/internal/api"
	"github.com/marinohq/beluga/beluga-go/internal/client"
	"github.com/marinohq/beluga/beluga-go/internal/discovery/invite"
)

// contactNode answers the G2 methods and records the params it got.
type contactNode struct {
	got     map[string]map[string]any
	uri     string
	waiting bool // contact.add answers code 4: the node keeps trying
	python  bool // contact.pending is unknown
}

func (f *contactNode) Call(method string, params, out any) error {
	if f.got == nil {
		f.got = map[string]map[string]any{}
	}
	p, _ := params.(map[string]any)
	f.got[method] = p
	switch method {
	case "invite.create":
		out.(*struct {
			URI string `json:"uri"`
		}).URI = f.uri
	case "contact.add":
		if f.waiting {
			return &api.Error{Code: api.CodeWaiting, Message: "your friend's Beluga isn't reachable yet"}
		}
		*out.(*client.Contact) = client.Contact{Short: alice, Name: "Bob\x1b[31m"}
	case "contact.pending":
		if f.python {
			return &api.Error{Code: api.CodeMethodNotFound, Message: "method not found"}
		}
		out.(*struct {
			Pending []client.Pending `json:"pending"`
		}).Pending = []client.Pending{{Short: alice, Name: "Bo\u200bb\x1b[31m", ExpiresMS: 5}, {Short: "not-a-short", Name: "x"}}
	case "contact.cancel":
	case "contact.safety":
		r := out.(*struct {
			Name     string `json:"name"`
			Number   string `json:"safety_number"`
			Verified bool   `json:"verified"`
		})
		r.Name, r.Number = "Bob", strings.TrimSpace(strings.Repeat("12345 ", 12))
	case "contact.verify":
		*out.(*client.Contact) = client.Contact{Short: alice, Verified: p["verified"].(bool)}
	case "contact.remove":
	default:
		return errors.New("unexpected " + method)
	}
	return nil
}

func testInvite(t *testing.T) string {
	t.Helper()
	inv := &invite.Invite{Pub: make([]byte, 32), Hints: []string{"/ip4/127.0.0.1/tcp/7401"}, Secret: make([]byte, 16), Exp: 2_000_000_000}
	uri, err := inv.URI()
	if err != nil {
		t.Fatal(err)
	}
	return uri
}

func TestCreateInvite(t *testing.T) {
	f := &contactNode{uri: testInvite(t)}
	inv, err := (&Service{API: f}).CreateInvite()
	if err != nil {
		t.Fatal(err)
	}
	if inv.URI != f.uri || inv.ExpiresAt != 2_000_000_000_000 {
		t.Fatalf("invite %+v", inv)
	}
	if back, err := invite.Parse(inv.Link); err != nil || !strings.HasPrefix(inv.Link, "https://") || back.Exp != 2_000_000_000 {
		t.Fatalf("web link %.60s: %v", inv.Link, err)
	}
	b64, ok := strings.CutPrefix(inv.QR, "data:image/png;base64,")
	png, err := base64.StdEncoding.DecodeString(b64)
	if !ok || err != nil || !strings.HasPrefix(string(png), "\x89PNG") {
		t.Fatalf("QR is not a PNG data URL: %.40s", inv.QR)
	}
	if f.got["invite.create"]["max_hints"] != qrHints {
		t.Fatalf("params %v", f.got["invite.create"])
	}
}

func TestAddContactChecksInput(t *testing.T) {
	f := &contactNode{}
	s := &Service{API: f}
	uri := testInvite(t)
	for _, tc := range []struct{ uri, name, want string }{
		{"", "", "paste"},
		{"https://example.org/x", "", "doesn't look like"},
		{strings.Repeat("a", MaxInvite+1), "", "too long"},
		{uri, strings.Repeat("n", 65), "too long"},
		{uri, "Bo\u202eb", "can't be shown"},
	} {
		if _, err := s.AddContact(tc.uri, tc.name); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("AddContact(%.20q, %q) = %v, want %q", tc.uri, tc.name, err, tc.want)
		}
	}
	if len(f.got) != 0 {
		t.Fatalf("bad input reached the node: %v", f.got)
	}
	c, err := s.AddContact("  "+uri+"\n", "")
	if err != nil || c.Waiting || c.Contact == nil || strings.ContainsRune(c.Contact.Name, 0x1b) {
		t.Fatalf("add %+v %v", c, err)
	}
	if _, named := f.got["contact.add"]["name"]; named || f.got["contact.add"]["uri"] != uri {
		t.Fatalf("params %v", f.got["contact.add"])
	}
}

// An inviter out of reach is not an error in the window: the node keeps trying, and the list of those it keeps
// arrives cleaned. A Python node keeps none.
func TestAddContactWaiting(t *testing.T) {
	f := &contactNode{waiting: true}
	s := &Service{API: f}
	got, err := s.AddContact(testInvite(t), "")
	if err != nil || !got.Waiting || got.Contact != nil {
		t.Fatalf("add %+v %v", got, err)
	}
	ps, err := s.Pending()
	if err != nil || len(ps) != 1 || ps[0].Short != alice || strings.ContainsRune(ps[0].Name, 0x1b) || ps[0].ExpiresMS != 5 {
		t.Fatalf("pending %+v %v", ps, err)
	}
	if err := s.CancelPending("nope"); err == nil {
		t.Fatal("cancelled a bad ID")
	}
	if err := s.CancelPending(alice); err != nil || f.got["contact.cancel"]["contact"] != alice {
		t.Fatalf("cancel %v %v", err, f.got["contact.cancel"])
	}
	f.python = true
	if ps, err := s.Pending(); err != nil || ps == nil || len(ps) != 0 {
		t.Fatalf("python pending %+v %v", ps, err)
	}
}

func TestVerifyAndRemove(t *testing.T) {
	f := &contactNode{}
	s := &Service{API: f}
	sf, err := s.Safety(alice)
	if err != nil || len(sf.Groups) != 12 || sf.Groups[0] != "12345" || !strings.HasPrefix(sf.QR, "data:image/png;base64,") {
		t.Fatalf("safety %+v %v", sf, err)
	}
	if c, err := s.SetVerified(alice, true); err != nil || !c.Verified {
		t.Fatalf("verify %+v %v", c, err)
	}
	if err := s.RemoveContact(alice); err != nil || f.got["contact.remove"]["contact"] != alice {
		t.Fatalf("remove %v %v", f.got["contact.remove"], err)
	}
	for _, bad := range []string{"", "ALICE", "../../etc"} {
		if _, err := s.Safety(bad); err == nil {
			t.Errorf("Safety(%q) accepted", bad)
		}
		if err := s.RemoveContact(bad); err == nil {
			t.Errorf("RemoveContact(%q) accepted", bad)
		}
	}
}

// The pending list and a give-up come through to the window, cleaned; a bad short ID doesn't.
func TestConvertPending(t *testing.T) {
	e, ok := convert(map[string]any{"type": "contact.pending", "pending": []any{
		map[string]any{"short": alice, "name": "Carol\x1b[31m", "since_ms": 1.0, "expires_ms": 2.0},
		map[string]any{"short": "<b>", "name": "x"},
	}})
	if !ok || len(e.Pending) != 1 || e.Pending[0].Short != alice || strings.ContainsRune(e.Pending[0].Name, 0x1b) {
		t.Fatalf("%+v %v", e, ok)
	}
	if e, ok := convert(map[string]any{"type": "contact.pending", "pending": []any{}}); !ok || len(e.Pending) != 0 {
		t.Fatalf("empty list: %+v %v", e, ok)
	}
	e, ok = convert(map[string]any{"type": "contact.add_failed", "short": alice, "name": "Carol", "error": "invite expired"})
	if !ok || e.Short != alice || e.Error != "invite expired" || e.Name != "Carol" {
		t.Fatalf("%+v %v", e, ok)
	}
	if _, ok := convert(map[string]any{"type": "contact.add_failed", "short": "x"}); ok {
		t.Fatal("bad short accepted")
	}
}
