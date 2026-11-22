package identity

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha512"
	"fmt"
	"math/big"
)

// X25519Private is the X25519 secret for an Ed25519 seed: the first half of SHA-512(seed), as in libsodium's
// crypto_sign_ed25519_sk_to_curve25519 (X25519 clamps it). Noise static keys (spec/py-transport.md) and the
// rendezvous pair secret (spec/app-protocol.md §6) use it.
func X25519Private(seed []byte) []byte {
	h := sha512.Sum512(seed)
	return h[:32]
}

var (
	fieldP = new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 255), big.NewInt(19))
	// curveD is the Edwards25519 constant d = -121665/121666 mod p.
	curveD = func() *big.Int {
		n := new(big.Int).Neg(big.NewInt(121665))
		inv := new(big.Int).ModInverse(big.NewInt(121666), fieldP)
		return n.Mul(n, inv).Mod(n, fieldP)
	}()
)

// X25519Public maps an Ed25519 public key to its X25519 u-coordinate, u = (1 + y) / (1 - y) mod p
// (crypto_sign_ed25519_pk_to_curve25519), after checking that the key decodes to a curve point.
func X25519Public(pub ed25519.PublicKey) ([]byte, error) {
	if len(pub) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("%w: public key must be 32 bytes", ErrInvalid)
	}
	le := bytes.Clone(pub)
	le[31] &= 0x7f
	for i, j := 0, len(le)-1; i < j; i, j = i+1, j-1 {
		le[i], le[j] = le[j], le[i]
	}
	y := new(big.Int).SetBytes(le)
	one := big.NewInt(1)
	if y.Cmp(fieldP) >= 0 || y.Cmp(one) == 0 {
		return nil, fmt.Errorf("%w: not an Ed25519 public key", ErrInvalid)
	}
	// A point exists for y only if x² = (y² − 1) / (d·y² + 1) is a square mod p.
	y2 := new(big.Int).Mul(y, y)
	y2.Mod(y2, fieldP)
	num := new(big.Int).Sub(y2, one)
	den := new(big.Int).Mul(curveD, y2)
	den.Add(den, one).Mod(den, fieldP)
	x2 := num.Mul(num, new(big.Int).ModInverse(den, fieldP))
	x2.Mod(x2, fieldP)
	if x2.Sign() != 0 && big.Jacobi(x2, fieldP) != 1 {
		return nil, fmt.Errorf("%w: not an Ed25519 public key", ErrInvalid)
	}
	oneMinusY := new(big.Int).Sub(one, y)
	oneMinusY.Mod(oneMinusY, fieldP)
	u := new(big.Int).Add(one, y)
	u.Mul(u, new(big.Int).ModInverse(oneMinusY, fieldP))
	u.Mod(u, fieldP)
	out := make([]byte, 32)
	u.FillBytes(out)
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}
