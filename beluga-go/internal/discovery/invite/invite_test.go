package invite

import (
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/testvec"
)

type inviteVectors struct {
	Vectors []struct {
		Name      string   `json:"name"`
		PubHex    string   `json:"pub_hex"`
		Hints     []string `json:"hints"`
		SecretHex string   `json:"secret_hex"`
		Exp       uint64   `json:"exp"`
		URI       string   `json:"uri"`
		Link      string   `json:"link"`
	} `json:"vectors"`
	Invalid []struct {
		Name string `json:"name"`
		URI  string `json:"uri"`
	} `json:"invalid_uris"`
}

func TestVectors(t *testing.T) {
	t.Parallel()
	var vs inviteVectors
	testvec.Load(t, "invite.json", &vs)
	for _, v := range vs.Vectors {
		t.Run(v.Name, func(t *testing.T) {
			t.Parallel()
			inv := &Invite{Pub: testvec.Hex(t, v.PubHex), Hints: v.Hints, Secret: testvec.Hex(t, v.SecretHex), Exp: v.Exp}
			uri, err := inv.URI()
			if err != nil {
				t.Fatal(err)
			}
			if uri != v.URI {
				t.Fatalf("uri\n got %s\nwant %s", uri, v.URI)
			}
			if link := WebLink(uri); link != v.Link {
				t.Fatalf("link\n got %s\nwant %s", link, v.Link)
			}
			for _, form := range []string{v.URI, v.Link, Scheme + strings.ToUpper(strings.TrimPrefix(v.URI, Scheme))} {
				back, err := Parse(form)
				if err != nil {
					t.Fatal(err)
				}
				if hex.EncodeToString(back.Pub) != v.PubHex || !slices.Equal(back.Hints, v.Hints) || back.Exp != v.Exp {
					t.Error("parse mismatch")
				}
			}
			if strings.Contains(inv.String(), v.SecretHex) {
				t.Error("String() leaks the secret")
			}
		})
	}
	for _, v := range vs.Invalid {
		t.Run("invalid/"+v.Name, func(t *testing.T) {
			t.Parallel()
			if _, err := Parse(v.URI); !errors.Is(err, ErrInvalid) {
				t.Errorf("want ErrInvalid, got %v", err)
			}
		})
	}
}

func TestExpired(t *testing.T) {
	t.Parallel()
	inv := &Invite{Exp: 100}
	if !inv.Expired(time.Unix(100, 0)) || inv.Expired(time.Unix(99, 0)) {
		t.Error("expiry boundary wrong")
	}
}
