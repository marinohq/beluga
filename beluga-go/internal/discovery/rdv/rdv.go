package rdv

import (
	"bytes"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/chacha20poly1305"

	"github.com/marinohq/beluga/beluga-go/internal/cborx"
	"github.com/marinohq/beluga/beluga-go/internal/identity"
	"github.com/marinohq/beluga/beluga-go/internal/wire"
)

// Record layout and limits (§6).
const (
	EpochSeconds = 86400
	Namespace    = "beluga-rdv"
	KeyPrefix    = "/" + Namespace + "/"
	NonceLen     = chacha20poly1305.NonceSize
	tagLen       = chacha20poly1305.Overhead
	MaxHints     = 16
	MaxHintLen   = 256
)

// recordBuckets are the only padded sizes a record may use, so values are 284 or 1052 bytes.
var recordBuckets = [...]int{256, 1024}

// ErrInvalid reports a record that must be rejected, or keys that cannot form a pair secret.
var ErrInvalid = errors.New("rdv: invalid")

// EpochOf returns floor(unixSeconds / 86400); times before 1970 count as epoch 0.
func EpochOf(unixSeconds int64) uint64 {
	if unixSeconds < 0 {
		return 0
	}
	return uint64(unixSeconds / EpochSeconds)
}

// PairSecret is the same 32 bytes on both sides: HKDF over the static X25519 of the two identities.
func PairSecret(my ed25519.PrivateKey, theirPub ed25519.PublicKey) ([]byte, error) {
	myPub := my.Public().(ed25519.PublicKey)
	if bytes.Equal(myPub, theirPub) {
		return nil, fmt.Errorf("%w: pair secret needs two different keys", ErrInvalid)
	}
	priv, err := ecdh.X25519().NewPrivateKey(identity.X25519Private(my.Seed())) // clamped by X25519
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	u, err := identity.X25519Public(theirPub)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	peer, err := ecdh.X25519().NewPublicKey(u)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	dh, err := priv.ECDH(peer) // returns an error for an all-zero result
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	lo, hi := []byte(myPub), []byte(theirPub)
	if bytes.Compare(lo, hi) > 0 {
		lo, hi = hi, lo
	}
	info := append(append([]byte("beluga/pair"), lo...), hi...)
	return hkdf.Key(sha256.New, dh, nil, string(info), 32)
}

// Keys are one direction's record keys for one epoch. Never log them.
type Keys struct {
	KeyID   [32]byte
	AEADKey [32]byte
}

// String keeps keys out of logs.
func (Keys) String() string { return "rdv.Keys(…)" }

// DHTKey is the record's key in the DHT: "/beluga-rdv/" ‖ key_id.
func (k Keys) DHTKey() string { return KeyPrefix + string(k.KeyID[:]) }

// RecordKeys derives the keys under which publisherPub publishes for its contact in epoch.
func RecordKeys(pairSecret []byte, epoch uint64, publisherPub ed25519.PublicKey) (Keys, error) {
	var salt [8]byte
	binary.BigEndian.PutUint64(salt[:], epoch)
	okm, err := hkdf.Key(sha256.New, pairSecret, salt[:], "beluga/rdv"+string(publisherPub), 64)
	if err != nil {
		return Keys{}, err
	}
	var k Keys
	copy(k.KeyID[:], okm[:32])
	copy(k.AEADKey[:], okm[32:])
	return k, nil
}

// Record is a decrypted rendezvous record.
type Record struct {
	Published uint64
	Hints     []string
}

type body struct {
	Published uint64   `cbor:"0,keyasint"`
	Hints     []string `cbor:"1,keyasint"`
}

func checkHints(hints []string) error {
	if len(hints) < 1 || len(hints) > MaxHints {
		return fmt.Errorf("%w: record: 1-16 hints", ErrInvalid)
	}
	for _, h := range hints {
		if len(h) > MaxHintLen {
			return fmt.Errorf("%w: record: hint longer than 256 bytes", ErrInvalid)
		}
	}
	return nil
}

func padRecord(b []byte) ([]byte, error) {
	content := 2 + len(b)
	for _, total := range recordBuckets {
		if content <= total {
			out := make([]byte, total)
			binary.BigEndian.PutUint16(out, uint16(total-content)) //nolint:gosec // total ≤ 1024
			copy(out[2:], b)
			return out, nil
		}
	}
	return nil, fmt.Errorf("%w: record: body too large", ErrInvalid)
}

// Sizes are the only valid record value lengths (284 and 1052 bytes).
func Sizes() [2]int {
	return [2]int{NonceLen + recordBuckets[0] + tagLen, NonceLen + recordBuckets[1] + tagLen}
}

// Seal encrypts a record. A nil nonce means a random one; tests pass a fixed nonce for the vectors.
func Seal(k Keys, published uint64, hints []string, nonce []byte) ([]byte, error) {
	if err := checkHints(hints); err != nil {
		return nil, err
	}
	b, err := cborx.Marshal(body{Published: published, Hints: hints})
	if err != nil {
		return nil, err
	}
	padded, err := padRecord(b)
	if err != nil {
		return nil, err
	}
	if nonce == nil {
		nonce = make([]byte, NonceLen)
		if _, err := rand.Read(nonce); err != nil {
			return nil, err
		}
	}
	if len(nonce) != NonceLen {
		return nil, fmt.Errorf("%w: nonce must be 12 bytes", ErrInvalid)
	}
	aead, err := chacha20poly1305.New(k.AEADKey[:])
	if err != nil {
		return nil, err
	}
	return aead.Seal(bytes.Clone(nonce), nonce, padded, k.KeyID[:]), nil
}

// Open decrypts and strictly checks a record against the reader's clock (now, Unix seconds).
func Open(k Keys, value []byte, now int64) (*Record, error) {
	if !validSize(len(value)) {
		return nil, fmt.Errorf("%w: record: wrong size", ErrInvalid)
	}
	aead, err := chacha20poly1305.New(k.AEADKey[:])
	if err != nil {
		return nil, err
	}
	padded, err := aead.Open(nil, value[:NonceLen], value[NonceLen:], k.KeyID[:])
	if err != nil {
		return nil, fmt.Errorf("%w: record: does not decrypt", ErrInvalid)
	}
	content, err := wire.Unpad(padded)
	if err != nil {
		return nil, fmt.Errorf("%w: record: %w", ErrInvalid, err)
	}
	var b body
	if err := cborx.Unmarshal(content, &b); err != nil {
		return nil, fmt.Errorf("%w: record cbor: %w", ErrInvalid, err)
	}
	if err := checkHints(b.Hints); err != nil {
		return nil, err
	}
	if b.Published/EpochSeconds > EpochOf(now)+1 {
		return nil, fmt.Errorf("%w: record: published too far in the future", ErrInvalid)
	}
	return &Record{Published: b.Published, Hints: b.Hints}, nil
}

func validSize(n int) bool {
	s := Sizes()
	return n == s[0] || n == s[1]
}

// Validator is the DHT record validator for the "beluga-rdv" namespace. Without the pair secret
// a DHT peer can only check the key and value lengths.
type Validator struct{}

// Validate implements record.Validator.
func (Validator) Validate(key string, value []byte) error {
	if !strings.HasPrefix(key, KeyPrefix) || len(key) != len(KeyPrefix)+32 || !validSize(len(value)) {
		return fmt.Errorf("%w: dht entry", ErrInvalid)
	}
	return nil
}

// Select implements record.Validator. Records are opaque to DHT peers, so any copy is as good as
// another; readers try every value they receive (internal/discovery/dht).
func (Validator) Select(string, [][]byte) (int, error) { return 0, nil }
