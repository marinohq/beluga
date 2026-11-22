package backup

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/marinohq/beluga/beluga-go/internal/identity"
)

// cheap Argon2id cost: the format is under test here, not the KDF.
var cheap = identity.KDFParams{MemoryKiB: 64, Passes: 1, Lanes: 1}

func TestSealOpenRoundTrip(t *testing.T) {
	t.Parallel()
	code, err := NewCode()
	if err != nil {
		t.Fatal(err)
	}
	if len(code) != 39 || strings.Count(code, "-") != 7 {
		t.Fatalf("code %q: want 8 groups of 4", code)
	}
	in := Contents{
		Seed: bytes.Repeat([]byte{7}, 32), Profile: "Sam",
		Contacts: []Contact{{Pub: bytes.Repeat([]byte{1}, 32), Name: "alice", Hints: []string{"/ip4/10.0.0.1/tcp/7401"}, AddedAt: 5, Verified: true}},
		Messages: []Message{{ID: bytes.Repeat([]byte{2}, 16), Contact: bytes.Repeat([]byte{1}, 32), Text: "hi", SentAtMS: 9, State: "delivered", Outgoing: true}},
	}
	data, err := Seal(in, code, cheap)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("alice")) || bytes.Contains(data, in.Seed) {
		t.Fatal("plaintext in the backup file")
	}
	// The code is accepted in lower case and without dashes too.
	out, err := Open(data, strings.ToLower(strings.ReplaceAll(code, "-", " ")))
	if err != nil {
		t.Fatal(err)
	}
	if out.Profile != "Sam" || len(out.Contacts) != 1 || !out.Contacts[0].Verified || len(out.Messages) != 1 || out.Messages[0].Text != "hi" {
		t.Fatalf("round trip: %+v", out)
	}
}

func TestOpenRejects(t *testing.T) {
	t.Parallel()
	code, _ := NewCode()
	other, _ := NewCode()
	data, err := Seal(Contents{Seed: make([]byte, 32)}, code, cheap)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Open(data, other); !errors.Is(err, ErrCode) {
		t.Errorf("wrong code: %v", err)
	}
	flipped := bytes.Clone(data)
	flipped[len(flipped)-1] ^= 1
	if _, err := Open(flipped, code); !errors.Is(err, ErrCode) {
		t.Errorf("altered file: %v", err)
	}
	if _, err := Open(data, "not-a-code"); err == nil || errors.Is(err, ErrCode) {
		t.Errorf("malformed code: %v", err)
	}
	// An encrypted identity file is not a backup, even with the right passphrase bytes.
	id, _ := identity.Generate()
	key, _ := parseCode(code)
	idFile, err := id.MarshalEncrypted(key, cheap)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Open(idFile, code); err == nil || errors.Is(err, ErrCode) {
		t.Errorf("identity file opened as a backup: %v", err)
	}
}
