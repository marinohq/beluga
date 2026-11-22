package rdv_test

import (
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"testing"

	"github.com/marinohq/beluga/beluga-go/internal/discovery/rdv"
	"github.com/marinohq/beluga/beluga-go/internal/testvec"
)

type keysVec struct {
	KeyIDHex   string `json:"key_id_hex"`
	AEADKeyHex string `json:"aead_key_hex"`
	DHTKeyHex  string `json:"dht_key_hex"`
}

type vectors struct {
	SeedA         string  `json:"seed_a_hex"`
	PubA          string  `json:"pub_a_hex"`
	SeedB         string  `json:"seed_b_hex"`
	PubB          string  `json:"pub_b_hex"`
	PairSecretHex string  `json:"pair_secret_hex"`
	Now           int64   `json:"now"`
	Epoch         uint64  `json:"epoch"`
	PublisherA    keysVec `json:"publisher_a"`
	PublisherB    keysVec `json:"publisher_b"`
	Records       []struct {
		Name      string   `json:"name"`
		Published uint64   `json:"published"`
		Hints     []string `json:"hints"`
		NonceHex  string   `json:"nonce_hex"`
		ValueHex  string   `json:"value_hex"`
		Size      int      `json:"size"`
	} `json:"records"`
	Invalid []struct {
		Name     string `json:"name"`
		ValueHex string `json:"value_hex"`
		Keys     string `json:"keys"`
	} `json:"invalid"`
}

func load(t *testing.T) vectors {
	t.Helper()
	var v vectors
	testvec.Load(t, "rendezvous.json", &v)
	return v
}

func keysOf(t *testing.T, kv keysVec) rdv.Keys {
	t.Helper()
	var k rdv.Keys
	copy(k.KeyID[:], testvec.Hex(t, kv.KeyIDHex))
	copy(k.AEADKey[:], testvec.Hex(t, kv.AEADKeyHex))
	return k
}

func TestPairSecretBothSides(t *testing.T) {
	v := load(t)
	a := ed25519.NewKeyFromSeed(testvec.Hex(t, v.SeedA))
	b := ed25519.NewKeyFromSeed(testvec.Hex(t, v.SeedB))
	for _, c := range []struct {
		me    ed25519.PrivateKey
		other string
	}{{a, v.PubB}, {b, v.PubA}} {
		s, err := rdv.PairSecret(c.me, testvec.Hex(t, c.other))
		if err != nil {
			t.Fatal(err)
		}
		if got := hex.EncodeToString(s); got != v.PairSecretHex {
			t.Fatalf("pair secret = %s, want %s", got, v.PairSecretHex)
		}
	}
}

func TestRecordKeys(t *testing.T) {
	v := load(t)
	if got := rdv.EpochOf(v.Now); got != v.Epoch {
		t.Fatalf("epoch = %d, want %d", got, v.Epoch)
	}
	secret := testvec.Hex(t, v.PairSecretHex)
	for _, c := range []struct {
		pub  string
		want keysVec
	}{{v.PubA, v.PublisherA}, {v.PubB, v.PublisherB}} {
		k, err := rdv.RecordKeys(secret, v.Epoch, testvec.Hex(t, c.pub))
		if err != nil {
			t.Fatal(err)
		}
		if k != keysOf(t, c.want) {
			t.Fatal("record keys differ from the vector")
		}
		if got := hex.EncodeToString([]byte(k.DHTKey())); got != c.want.DHTKeyHex {
			t.Fatalf("dht key = %s, want %s", got, c.want.DHTKeyHex)
		}
	}
}

func TestRecords(t *testing.T) {
	v := load(t)
	k := keysOf(t, v.PublisherA)
	for _, r := range v.Records {
		t.Run(r.Name, func(t *testing.T) {
			value, err := rdv.Seal(k, r.Published, r.Hints, testvec.Hex(t, r.NonceHex))
			if err != nil {
				t.Fatal(err)
			}
			if got := hex.EncodeToString(value); got != r.ValueHex || len(value) != r.Size {
				t.Fatalf("sealed record differs from the vector (%d bytes)", len(value))
			}
			rec, err := rdv.Open(k, value, v.Now)
			if err != nil {
				t.Fatal(err)
			}
			if rec.Published != r.Published || len(rec.Hints) != len(r.Hints) || rec.Hints[0] != r.Hints[0] {
				t.Fatalf("opened %+v", rec)
			}
			if err := (rdv.Validator{}).Validate(k.DHTKey(), value); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestInvalidRecordsRejected(t *testing.T) {
	v := load(t)
	for _, r := range v.Invalid {
		t.Run(r.Name, func(t *testing.T) {
			kv := v.PublisherA
			if r.Keys == "publisher_b" {
				kv = v.PublisherB
			}
			if _, err := rdv.Open(keysOf(t, kv), testvec.Hex(t, r.ValueHex), v.Now); !errors.Is(err, rdv.ErrInvalid) {
				t.Fatalf("err = %v, want ErrInvalid", err)
			}
		})
	}
}

func TestRandomNonceAndLimits(t *testing.T) {
	_, priv, _ := ed25519.GenerateKey(nil)
	other, _, _ := ed25519.GenerateKey(nil)
	s, err := rdv.PairSecret(priv, other)
	if err != nil {
		t.Fatal(err)
	}
	k, _ := rdv.RecordKeys(s, 1, priv.Public().(ed25519.PublicKey))
	v1, _ := rdv.Seal(k, 0, []string{"x"}, nil)
	v2, _ := rdv.Seal(k, 0, []string{"x"}, nil)
	if string(v1) == string(v2) || len(v1) != 284 {
		t.Fatal("expected random nonces and a 284-byte record")
	}
	long := make([]string, 17)
	for i := range long {
		long[i] = "h"
	}
	for _, hints := range [][]string{nil, long, {string(make([]byte, 257))}} {
		if _, err := rdv.Seal(k, 0, hints, nil); !errors.Is(err, rdv.ErrInvalid) {
			t.Fatalf("hints %d accepted", len(hints))
		}
	}
	if _, err := rdv.PairSecret(priv, priv.Public().(ed25519.PublicKey)); !errors.Is(err, rdv.ErrInvalid) {
		t.Fatal("same key accepted")
	}
	if err := (rdv.Validator{}).Validate(rdv.KeyPrefix+"short", v1); err == nil {
		t.Fatal("short key accepted")
	}
}
