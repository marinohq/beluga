package desktop

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/marinohq/beluga/beluga-go/internal/client"
	"github.com/marinohq/beluga/beluga-go/internal/discovery/invite"
)

// contactNode answers the G2 methods and records the params it got.
type contactNode struct {
	got map[string]map[string]any
	uri string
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
		*out.(*client.Contact) = client.Contact{Short: alice, Name: "Bob\x1b[31m"}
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
	if err != nil || strings.ContainsRune(c.Name, 0x1b) {
		t.Fatalf("add %+v %v", c, err)
	}
	if _, named := f.got["contact.add"]["name"]; named || f.got["contact.add"]["uri"] != uri {
		t.Fatalf("params %v", f.got["contact.add"])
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
