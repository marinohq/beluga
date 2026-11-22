package identity

import (
	"crypto/sha512"
	"encoding/binary"
	"fmt"
	"strings"
)

// Safety numbers for verifying a contact (spec/app-protocol.md §1.2). Computed locally, never sent.
const (
	safetyPrefix     = "beluga safety v1"
	SafetyIterations = 5200
	safetyGroups     = 6 // per half
)

// SafetyHalf returns the 30-digit half that depends on one 32-byte public key.
func SafetyHalf(pub []byte) (string, error) {
	if len(pub) != 32 {
		return "", fmt.Errorf("%w: public key must be 32 bytes", ErrInvalid)
	}
	h := sha512.New()
	h.Write([]byte(safetyPrefix))
	h.Write(pub)
	d := h.Sum(nil)
	for range SafetyIterations {
		h.Reset()
		h.Write(d)
		h.Write(pub)
		d = h.Sum(d[:0])
	}
	var b strings.Builder
	for i := range safetyGroups {
		var buf [8]byte
		copy(buf[3:], d[i*5:i*5+5]) // 5 bytes, big-endian
		fmt.Fprintf(&b, "%05d", binary.BigEndian.Uint64(buf[:])%100000)
	}
	return b.String(), nil
}

// SafetyNumber returns the 60-digit number both contacts see, as twelve space-separated groups of five.
func SafetyNumber(mine, theirs []byte) (string, error) {
	a, err := SafetyHalf(mine)
	if err != nil {
		return "", err
	}
	b, err := SafetyHalf(theirs)
	if err != nil {
		return "", err
	}
	if b < a {
		a, b = b, a
	}
	digits := a + b
	groups := make([]string, 0, len(digits)/5)
	for i := 0; i < len(digits); i += 5 {
		groups = append(groups, digits[i:i+5])
	}
	return strings.Join(groups, " "), nil
}
