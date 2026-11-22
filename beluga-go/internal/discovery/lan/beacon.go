package lan

import (
	"bytes"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"slices"

	"github.com/fxamacker/cbor/v2"

	"github.com/marinohq/beluga/beluga-go/internal/cborx"
)

// Wire constants (spec §7).
const (
	Group           = "239.255.66.85" // administratively scoped (RFC 2365)
	Port            = 7402
	Version         = 1 // version 0 carried the public key in the clear: retired
	TransportPy     = 0 // the Python transport profile over TCP
	TransportLibp2p = 1 // libp2p over TCP (this node)
	NonceLen        = 16
	TagLen          = 8
	MaxTags         = 64
	MaxLen          = 1024
)

// TagBuckets are the allowed tag counts: a beacon reveals only which bucket its sender's contact count falls in.
var TagBuckets = [...]int{8, 16, 32, 64}

// ErrBeacon reports a datagram that is not a valid beacon.
var ErrBeacon = errors.New("lan: not a valid beacon")

// Beacon is one decoded beacon.
type Beacon struct {
	Nonce     []byte
	Port      uint64
	Transport uint64
	Tags      [][]byte
}

type wireBeacon struct {
	Version   uint64   `cbor:"0,keyasint"`
	Nonce     []byte   `cbor:"1,keyasint"`
	Port      uint64   `cbor:"2,keyasint"`
	Transport uint64   `cbor:"3,keyasint"`
	Tags      [][]byte `cbor:"4,keyasint"`
}

// Key is the key a sender's tags for one contact are made with: HKDF-SHA256(pair secret, info "beluga/lan" ‖
// sender's public key). Never log it.
func Key(pairSecret, senderPub []byte) ([]byte, error) {
	return hkdf.Key(sha256.New, pairSecret, nil, "beluga/lan"+string(senderPub), 32)
}

// Tag is HMAC-SHA256(key, nonce), first 8 bytes.
func Tag(key, nonce []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write(nonce)
	return m.Sum(nil)[:TagLen]
}

func check(b *Beacon) error {
	switch {
	case len(b.Nonce) != NonceLen:
		return fmt.Errorf("%w: nonce must be %d bytes", ErrBeacon, NonceLen)
	case b.Port < 1 || b.Port > 65535:
		return fmt.Errorf("%w: port outside 1-65535", ErrBeacon)
	case b.Transport != TransportPy && b.Transport != TransportLibp2p:
		return fmt.Errorf("%w: unknown transport", ErrBeacon)
	case !slices.Contains(TagBuckets[:], len(b.Tags)):
		return fmt.Errorf("%w: tag count must be 8, 16, 32 or 64", ErrBeacon)
	}
	for i, t := range b.Tags {
		if len(t) != TagLen {
			return fmt.Errorf("%w: tags must be %d bytes", ErrBeacon, TagLen)
		}
		if i > 0 && bytes.Compare(b.Tags[i-1], t) >= 0 {
			return fmt.Errorf("%w: tags must be distinct and ascending", ErrBeacon)
		}
	}
	return nil
}

// Encode checks b and returns its deterministic CBOR.
func Encode(b *Beacon) ([]byte, error) {
	if err := check(b); err != nil {
		return nil, err
	}
	return cborx.Marshal(wireBeacon{Version: Version, Nonce: b.Nonce, Port: b.Port, Transport: b.Transport, Tags: b.Tags})
}

// Decode is strict: exactly keys 0-4, version 1, canonical CBOR, and every rule of §7.
func Decode(data []byte) (*Beacon, error) {
	if len(data) > MaxLen {
		return nil, fmt.Errorf("%w: too long", ErrBeacon)
	}
	var keys map[uint64]cbor.RawMessage
	if err := cborx.Unmarshal(data, &keys); err != nil || len(keys) != 5 {
		return nil, fmt.Errorf("%w: expected keys 0-4", ErrBeacon)
	}
	for k := range keys {
		if k > 4 {
			return nil, fmt.Errorf("%w: unexpected key %d", ErrBeacon, k)
		}
	}
	var w wireBeacon
	if err := cborx.Unmarshal(data, &w); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrBeacon, err)
	}
	if w.Version != Version {
		return nil, fmt.Errorf("%w: not a version 1 beacon", ErrBeacon)
	}
	b := &Beacon{Nonce: w.Nonce, Port: w.Port, Transport: w.Transport, Tags: w.Tags}
	again, err := Encode(b)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(again, data) {
		return nil, fmt.Errorf("%w: non-canonical encoding", ErrBeacon)
	}
	return b, nil
}

// Make returns beacons that tag each key once, at most 64 per beacon, padded with random filler. With no keys it
// still returns one beacon of filler, so a node without contacts looks like any other. rnd is crypto/rand when nil.
func Make(keys [][]byte, port, transport uint64, rnd io.Reader) ([][]byte, error) {
	if rnd == nil {
		rnd = rand.Reader
	}
	var out [][]byte
	for i := 0; i == 0 || i < len(keys); i += MaxTags {
		chunk := keys[i:min(i+MaxTags, len(keys))]
		nonce := make([]byte, NonceLen)
		if _, err := io.ReadFull(rnd, nonce); err != nil {
			return nil, fmt.Errorf("lan: nonce: %w", err)
		}
		tags := map[string]bool{}
		for _, k := range chunk {
			tags[string(Tag(k, nonce))] = true
		}
		size := TagBuckets[0]
		for _, n := range TagBuckets {
			if n >= len(tags) {
				size = n
				break
			}
		}
		for len(tags) < size {
			filler := make([]byte, TagLen)
			if _, err := io.ReadFull(rnd, filler); err != nil {
				return nil, fmt.Errorf("lan: filler: %w", err)
			}
			tags[string(filler)] = true
		}
		b := &Beacon{Nonce: nonce, Port: port, Transport: transport}
		for t := range tags {
			b.Tags = append(b.Tags, []byte(t))
		}
		slices.SortFunc(b.Tags, bytes.Compare)
		msg, err := Encode(b)
		if err != nil {
			return nil, err
		}
		out = append(out, msg)
	}
	return out, nil
}

// Recognise returns the contact (public key) whose tag is in b, given each contact's key for its own beacons
// (keyed by the contact's public key as a string). It returns false for a stranger and for this node's own beacon.
func Recognise(b *Beacon, contactKeys map[string][]byte) ([]byte, bool) {
	have := make(map[string]bool, len(b.Tags))
	for _, t := range b.Tags {
		have[string(t)] = true
	}
	for pub, key := range contactKeys {
		if have[string(Tag(key, b.Nonce))] {
			return []byte(pub), true
		}
	}
	return nil, false
}
