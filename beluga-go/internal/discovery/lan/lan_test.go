package lan_test

import (
	"bytes"
	"crypto/ed25519"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/discovery/lan"
	"github.com/marinohq/beluga/beluga-go/internal/discovery/rdv"
	"github.com/marinohq/beluga/beluga-go/internal/testvec"
)

type vectors struct {
	ASeed      string `json:"a_seed_hex"`
	BSeed      string `json:"b_seed_hex"`
	PairSecret string `json:"pair_secret_hex"`
	KeyAB      string `json:"lan_key_a_to_b_hex"`
	KeyBA      string `json:"lan_key_b_to_a_hex"`
	Nonce      string `json:"nonce_hex"`
	TagAB      string `json:"tag_a_to_b_hex"`
	Beacon     struct {
		Port      uint64 `json:"port"`
		Transport uint64 `json:"transport"`
		Hex       string `json:"hex"`
	} `json:"beacon"`
	Libp2p  string `json:"valid_libp2p_beacon_hex"`
	Invalid []struct {
		Name string `json:"name"`
		Hex  string `json:"beacon_hex"`
	} `json:"invalid_beacons"`
}

func TestVectors(t *testing.T) {
	t.Parallel()
	var v vectors
	testvec.Load(t, "lan.json", &v)
	a := ed25519.NewKeyFromSeed(testvec.Hex(t, v.ASeed))
	b := ed25519.NewKeyFromSeed(testvec.Hex(t, v.BSeed))
	aPub, bPub := a.Public().(ed25519.PublicKey), b.Public().(ed25519.PublicKey)
	secret, err := rdv.PairSecret(b, aPub) // computed on B's side
	if err != nil || !bytes.Equal(secret, testvec.Hex(t, v.PairSecret)) {
		t.Fatalf("pair secret: %x %v", secret, err)
	}
	kab, _ := lan.Key(secret, aPub)
	kba, _ := lan.Key(secret, bPub)
	if !bytes.Equal(kab, testvec.Hex(t, v.KeyAB)) || !bytes.Equal(kba, testvec.Hex(t, v.KeyBA)) {
		t.Fatal("lan keys differ from the vectors")
	}
	if !bytes.Equal(lan.Tag(kab, testvec.Hex(t, v.Nonce)), testvec.Hex(t, v.TagAB)) {
		t.Fatal("tag differs")
	}
	raw := testvec.Hex(t, v.Beacon.Hex)
	got, err := lan.Decode(raw)
	if err != nil || got.Port != v.Beacon.Port || got.Transport != v.Beacon.Transport {
		t.Fatalf("decode: %+v %v", got, err)
	}
	if again, _ := lan.Encode(got); !bytes.Equal(again, raw) {
		t.Fatal("re-encoding differs")
	}
	if pub, ok := lan.Recognise(got, map[string][]byte{string(aPub): kab}); !ok || !bytes.Equal(pub, aPub) {
		t.Fatal("B did not recognise A")
	}
	if _, ok := lan.Recognise(got, map[string][]byte{string(aPub): kba}); ok {
		t.Fatal("the wrong direction's key matched")
	}
	if b, err := lan.Decode(testvec.Hex(t, v.Libp2p)); err != nil || b.Transport != lan.TransportLibp2p {
		t.Fatalf("libp2p beacon: %v", err)
	}
	for _, c := range v.Invalid {
		if _, err := lan.Decode(testvec.Hex(t, c.Hex)); !errors.Is(err, lan.ErrBeacon) {
			t.Errorf("%s accepted: %v", c.Name, err)
		}
	}
}

func TestMakePadsAndHides(t *testing.T) {
	t.Parallel()
	for contacts, want := range map[int][]int{0: {8}, 9: {16}, 64: {64}, 70: {64, 8}} {
		keys := make([][]byte, contacts)
		for i := range keys {
			keys[i] = bytes.Repeat([]byte{byte(i)}, 32)
		}
		msgs, err := lan.Make(keys, 7401, lan.TransportLibp2p, nil)
		if err != nil || len(msgs) != len(want) {
			t.Fatalf("%d contacts: %d beacons %v", contacts, len(msgs), err)
		}
		for i, m := range msgs {
			b, err := lan.Decode(m)
			if err != nil || len(b.Tags) != want[i] {
				t.Fatalf("%d contacts, beacon %d: %v", contacts, i, err)
			}
		}
	}
	key := bytes.Repeat([]byte{1}, 32)
	m1, _ := lan.Make([][]byte{key}, 7401, lan.TransportLibp2p, nil)
	m2, _ := lan.Make([][]byte{key}, 7401, lan.TransportLibp2p, nil)
	b1, _ := lan.Decode(m1[0])
	b2, _ := lan.Decode(m2[0])
	for _, t1 := range b1.Tags {
		for _, t2 := range b2.Tags {
			if bytes.Equal(t1, t2) {
				t.Fatal("two beacons share a tag: a stable identifier")
			}
		}
	}
}

// Two services on this host: each hears the other's beacon (skipped where multicast isn't delivered).
func TestMulticast(t *testing.T) {
	t.Parallel()
	key := bytes.Repeat([]byte{7}, 32)
	pub := bytes.Repeat([]byte{9}, 32)
	heard := make(chan int, 8)
	rx, err := lan.Start(lan.Config{
		Port: 7411, OwnKeys: func() [][]byte { return nil },
		ContactKeys: func() map[string][]byte { return map[string][]byte{string(pub): key} },
		Found:       func(p []byte, _ net.IP, port int) { heard <- port },
	})
	if err != nil {
		t.Skipf("no multicast here: %v", err)
	}
	defer func() { _ = rx.Close() }()
	tx, err := lan.Start(lan.Config{
		Port: 7412, OwnKeys: func() [][]byte { return [][]byte{key} },
		ContactKeys: func() map[string][]byte { return nil }, Found: func([]byte, net.IP, int) {},
	})
	if err != nil {
		t.Skipf("no multicast here: %v", err)
	}
	defer func() { _ = tx.Close() }()
	select {
	case port := <-heard:
		if port != 7412 {
			t.Fatalf("port %d", port)
		}
	case <-time.After(3 * time.Second):
		t.Skip("multicast is not delivered on this host")
	}
}
