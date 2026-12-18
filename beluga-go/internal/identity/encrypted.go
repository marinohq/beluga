package identity

import (
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"runtime/debug"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"

	"github.com/marinohq/beluga/beluga-go/internal/cborx"
)

// File version 2 keeps the seed encrypted at rest (spec/app-protocol.md §1.1): Argon2id derives a key from the
// user's passphrase and ChaCha20-Poly1305 seals the seed, with the file header as associated data.

// FileVersionEncrypted is the encrypted identity file format.
const FileVersionEncrypted = 2

const (
	saltLen  = 16
	nonceLen = chacha20poly1305.NonceSize // 12
	ctLen    = 32 + chacha20poly1305.Overhead
)

// ErrPassphrase means the passphrase is missing (encrypted file), wrong, or the file was altered.
var ErrPassphrase = errors.New("identity: wrong or missing passphrase, or the identity file was changed")

// KDFParams is the Argon2id cost stored in the file. Lanes is Go's "threads" argument.
type KDFParams struct {
	Salt      []byte `cbor:"0,keyasint"`
	MemoryKiB uint32 `cbor:"1,keyasint"`
	Passes    uint32 `cbor:"2,keyasint"`
	Lanes     uint8  `cbor:"3,keyasint"`
}

// DefaultKDF is RFC 9106 §4's second recommended option: 64 MiB, 3 passes, 4 lanes.
var DefaultKDF = KDFParams{MemoryKiB: 64 * 1024, Passes: 3, Lanes: 4}

// check bounds the cost, so a crafted file can't make the node allocate gigabytes or spin for minutes.
func (p KDFParams) check() error {
	if p.Lanes < 1 || p.Lanes > 16 || p.Passes < 1 || p.Passes > 16 {
		return fmt.Errorf("%w: Argon2id passes/lanes out of range", ErrInvalid)
	}
	if p.MemoryKiB < 8*uint32(p.Lanes) || p.MemoryKiB > 1024*1024 {
		return fmt.Errorf("%w: Argon2id memory out of range", ErrInvalid)
	}
	if len(p.Salt) != saltLen {
		return fmt.Errorf("%w: salt must be %d bytes", ErrInvalid, saltLen)
	}
	return nil
}

type fileV2Header struct {
	Version uint64    `cbor:"0,keyasint"`
	KDF     KDFParams `cbor:"1,keyasint"`
	Nonce   []byte    `cbor:"2,keyasint"`
}

type fileV2 struct {
	Version    uint64    `cbor:"0,keyasint"`
	KDF        KDFParams `cbor:"1,keyasint"`
	Nonce      []byte    `cbor:"2,keyasint"`
	Ciphertext []byte    `cbor:"3,keyasint"`
}

func (h fileV2Header) aead(passphrase []byte) (aad []byte, c cipher.AEAD, err error) {
	if err := h.KDF.check(); err != nil {
		return nil, nil, err
	}
	if len(h.Nonce) != nonceLen {
		return nil, nil, fmt.Errorf("%w: nonce must be %d bytes", ErrInvalid, nonceLen)
	}
	if aad, err = cborx.Marshal(h); err != nil {
		return nil, nil, err
	}
	key := deriveKey(passphrase, h.KDF)
	c, err = chacha20poly1305.New(key)
	return aad, c, err
}

// deriveKey is Argon2id with p, then gives its memory back. Argon2id needs p.MemoryKiB (64 MiB by default) for a
// moment, and the Go runtime keeps freed memory for minutes before returning it to the system: a node unlocked with
// a passphrase stayed about 130 MiB bigger than one without (testbed/mem.sh: 162 MiB against 31 MiB). Returning it
// at once costs one garbage collection, a few milliseconds, once per unlock or protect.
func deriveKey(passphrase []byte, p KDFParams) []byte {
	key := argon2.IDKey(passphrase, p.Salt, p.Passes, p.MemoryKiB, p.Lanes, chacha20poly1305.KeySize)
	debug.FreeOSMemory()
	return key
}

// MarshalEncrypted encodes file version 2 with a fresh random salt and nonce.
func (i *Identity) MarshalEncrypted(passphrase []byte, p KDFParams) ([]byte, error) {
	salt, nonce := make([]byte, saltLen), make([]byte, nonceLen)
	if _, err := rand.Read(salt); err != nil {
		return nil, fmt.Errorf("identity: random salt: %w", err)
	}
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("identity: random nonce: %w", err)
	}
	p.Salt = salt
	return i.marshalEncrypted(passphrase, p, nonce)
}

// marshalEncrypted is MarshalEncrypted with a given salt (in p) and nonce; test vectors use it.
func (i *Identity) marshalEncrypted(passphrase []byte, p KDFParams, nonce []byte) ([]byte, error) {
	if len(passphrase) == 0 {
		return nil, fmt.Errorf("%w: empty passphrase", ErrPassphrase)
	}
	h := fileV2Header{Version: FileVersionEncrypted, KDF: p, Nonce: nonce}
	aad, c, err := h.aead(passphrase)
	if err != nil {
		return nil, err
	}
	ct := c.Seal(nil, nonce, i.priv.Seed(), aad)
	return cborx.Marshal(fileV2{Version: h.Version, KDF: h.KDF, Nonce: h.Nonce, Ciphertext: ct})
}

func parseV2(data, passphrase []byte) (*Identity, error) {
	var f fileV2
	if err := cborx.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if len(f.Ciphertext) != ctLen {
		return nil, fmt.Errorf("%w: ciphertext must be %d bytes", ErrInvalid, ctLen)
	}
	if len(passphrase) == 0 {
		return nil, fmt.Errorf("%w: the identity file is encrypted", ErrPassphrase)
	}
	h := fileV2Header{Version: f.Version, KDF: f.KDF, Nonce: f.Nonce}
	aad, c, err := h.aead(passphrase)
	if err != nil {
		return nil, err
	}
	seed, err := c.Open(nil, f.Nonce, f.Ciphertext, aad)
	if err != nil {
		return nil, ErrPassphrase
	}
	return FromSeed(seed)
}

// FileVersionOf returns an identity file's version without decrypting it.
func FileVersionOf(data []byte) (uint64, error) {
	v, err := cborx.MapUint(data, 0)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	return v, nil
}

// ParseWith decodes file version 1 or 2; version 2 needs the passphrase.
func ParseWith(data, passphrase []byte) (*Identity, error) {
	v, err := FileVersionOf(data)
	if err != nil {
		return nil, err
	}
	switch v {
	case FileVersion:
		return Parse(data)
	case FileVersionEncrypted:
		return parseV2(data, passphrase)
	}
	return nil, fmt.Errorf("%w: unsupported file version %d", ErrInvalid, v)
}

// LoadWith reads an identity file of either version.
func LoadWith(path string, passphrase []byte) (*Identity, error) {
	data, err := readFile(path)
	if err != nil {
		return nil, err
	}
	return ParseWith(data, passphrase)
}

// SaveEncrypted writes file version 2 with mode 0600. It replaces an existing file only after the new one was written
// and opened again with the passphrase; a crash leaves either the old file or the new.
func (i *Identity) SaveEncrypted(path string, passphrase []byte, p KDFParams) error {
	data, err := i.MarshalEncrypted(passphrase, p)
	if err != nil {
		return err
	}
	return writeFile(path, data, func(b []byte) error {
		got, err := ParseWith(b, passphrase)
		if err == nil && !got.PublicKey().Equal(i.PublicKey()) {
			err = ErrInvalid
		}
		return err
	})
}

// SealBlob encrypts plaintext the way file version 2 encrypts the seed (Argon2id + ChaCha20-Poly1305, header as
// associated data), under another version number, so one kind of file never opens as another. Backups use it.
func SealBlob(version uint64, passphrase, plaintext []byte, p KDFParams) ([]byte, error) {
	if len(passphrase) == 0 {
		return nil, fmt.Errorf("%w: empty passphrase", ErrPassphrase)
	}
	salt, nonce := make([]byte, saltLen), make([]byte, nonceLen)
	if _, err := rand.Read(salt); err != nil {
		return nil, fmt.Errorf("identity: random salt: %w", err)
	}
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("identity: random nonce: %w", err)
	}
	p.Salt = salt
	h := fileV2Header{Version: version, KDF: p, Nonce: nonce}
	aad, c, err := h.aead(passphrase)
	if err != nil {
		return nil, err
	}
	return cborx.Marshal(fileV2{Version: version, KDF: h.KDF, Nonce: nonce, Ciphertext: c.Seal(nil, nonce, plaintext, aad)})
}

// ErrSealed is OpenBlob's one error for a wrong passphrase or an altered blob (it never says which).
var ErrSealed = errors.New("wrong code, or the file was changed")

// OpenBlob reverses SealBlob. It rejects another version before deriving anything.
func OpenBlob(version uint64, data, passphrase []byte) ([]byte, error) {
	var f fileV2
	if err := cborx.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if f.Version != version {
		return nil, fmt.Errorf("%w: not this kind of file (version %d)", ErrInvalid, f.Version)
	}
	h := fileV2Header{Version: f.Version, KDF: f.KDF, Nonce: f.Nonce}
	aad, c, err := h.aead(passphrase)
	if err != nil {
		return nil, err
	}
	out, err := c.Open(nil, f.Nonce, f.Ciphertext, aad)
	if err != nil {
		return nil, ErrSealed
	}
	return out, nil
}
