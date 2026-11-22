// Package cborx holds the deterministic CBOR modes shared by all Beluga encoders
// (RFC 8949 §4.2.1 core deterministic encoding; spec/app-protocol.md).
package cborx

import (
	"bytes"
	"errors"
	"fmt"

	"github.com/fxamacker/cbor/v2"
)

// ErrNonCanonical is returned when input decodes but is not in deterministic form.
var ErrNonCanonical = errors.New("cbor: non-canonical encoding")

var (
	enc cbor.EncMode
	dec cbor.DecMode
)

func init() {
	var err error
	if enc, err = cbor.CoreDetEncOptions().EncMode(); err != nil {
		panic(err)
	}
	dec, err = cbor.DecOptions{
		DupMapKey:         cbor.DupMapKeyEnforcedAPF,
		IndefLength:       cbor.IndefLengthForbidden,
		ExtraReturnErrors: cbor.ExtraDecErrorUnknownField,
		MaxNestedLevels:   16,
	}.DecMode()
	if err != nil {
		panic(err)
	}
}

// Marshal encodes v deterministically.
func Marshal(v any) ([]byte, error) { return enc.Marshal(v) }

// Unmarshal decodes data strictly (no duplicates, no indefinite lengths, no unknown
// struct fields, no trailing bytes) and then requires that re-encoding v yields
// exactly data, which rejects every non-deterministic form.
func Unmarshal(data []byte, v any) error {
	if err := dec.Unmarshal(data, v); err != nil {
		return err
	}
	again, err := enc.Marshal(v)
	if err != nil {
		return err
	}
	if !bytes.Equal(again, data) {
		return ErrNonCanonical
	}
	return nil
}

// CheckCanonicalMap verifies that raw is a deterministic CBOR map.
func CheckCanonicalMap(raw []byte) error {
	if len(raw) == 0 || raw[0]>>5 != 5 {
		return errors.New("cbor: expected a map")
	}
	var generic any
	if err := Unmarshal(raw, &generic); err != nil {
		return fmt.Errorf("map: %w", err)
	}
	return nil
}

// MapUint reads one unsigned-integer value from a CBOR map with small integer keys, without
// decoding the rest strictly. It lets a reader pick a format version before a strict decode.
func MapUint(data []byte, key uint64) (uint64, error) {
	var m map[uint64]cbor.RawMessage
	if err := cbor.Unmarshal(data, &m); err != nil {
		return 0, err
	}
	raw, ok := m[key]
	if !ok {
		return 0, fmt.Errorf("cbor: missing key %d", key)
	}
	var v uint64
	if err := cbor.Unmarshal(raw, &v); err != nil {
		return 0, err
	}
	return v, nil
}
