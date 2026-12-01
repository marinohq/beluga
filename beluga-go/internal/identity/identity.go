package identity

import (
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/marinohq/beluga/beluga-go/internal/cborx"
)

// FileVersion is the identity file format version (spec/app-protocol.md §1).
const FileVersion = 1

// ErrInvalid reports malformed identity material.
var ErrInvalid = errors.New("identity: invalid")

// Identity is a node's long-term Ed25519 key. The zero value is not usable.
type Identity struct {
	priv ed25519.PrivateKey
}

type fileV1 struct {
	Version uint64 `cbor:"0,keyasint"`
	Seed    []byte `cbor:"1,keyasint"`
}

// FromSeed builds an Identity from a 32-byte Ed25519 seed.
func FromSeed(seed []byte) (*Identity, error) {
	if len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("%w: seed must be %d bytes", ErrInvalid, ed25519.SeedSize)
	}
	return &Identity{priv: ed25519.NewKeyFromSeed(seed)}, nil
}

// Generate creates a fresh random identity.
func Generate() (*Identity, error) {
	seed := make([]byte, ed25519.SeedSize)
	if _, err := rand.Read(seed); err != nil {
		return nil, fmt.Errorf("identity: random seed: %w", err)
	}
	return FromSeed(seed)
}

// PrivateKey returns the Ed25519 private key (also used as the libp2p host key).
func (i *Identity) PrivateKey() ed25519.PrivateKey { return i.priv }

// PublicKey returns the Ed25519 public key.
func (i *Identity) PublicKey() ed25519.PublicKey { return i.priv.Public().(ed25519.PublicKey) }

// NodeID returns SHA-256(public key).
func (i *Identity) NodeID() [32]byte { return sha256.Sum256(i.PublicKey()) }

// NodeIDOf returns SHA-256(pub) for a 32-byte Ed25519 public key.
func NodeIDOf(pub []byte) ([32]byte, error) {
	if len(pub) != ed25519.PublicKeySize {
		return [32]byte{}, fmt.Errorf("%w: public key must be 32 bytes", ErrInvalid)
	}
	return sha256.Sum256(pub), nil
}

// Short is the display form of a NodeID: lowercase hex of the first 8 bytes.
func Short(id [32]byte) string { return hex.EncodeToString(id[:8]) }

// String never includes key material, so an Identity is safe to log.
func (i *Identity) String() string { return "Identity(node=" + Short(i.NodeID()) + ")" }

// MarshalBinary encodes the identity file: CBOR {0: 1, 1: seed}.
func (i *Identity) MarshalBinary() ([]byte, error) {
	return cborx.Marshal(fileV1{Version: FileVersion, Seed: i.priv.Seed()})
}

// Parse decodes a version 1 identity file, rejecting other versions and non-canonical input.
// ParseWith also reads version 2.
func Parse(data []byte) (*Identity, error) {
	var f fileV1
	if err := cborx.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if f.Version != FileVersion {
		return nil, fmt.Errorf("%w: unsupported file version %d", ErrInvalid, f.Version)
	}
	return FromSeed(f.Seed)
}

// Save writes the identity file (version 1, seed in the clear) atomically with mode 0600.
func (i *Identity) Save(path string) error {
	data, err := i.MarshalBinary()
	if err != nil {
		return err
	}
	return writeFile(path, data, nil)
}

// crash marks the steps of writeFile; tests stop it at one.
var crash = func(string) {}

// writeFile replaces path with data, atomically and with mode 0600. The new file is written, synced and checked by
// verify (nil for no check) before the rename, so whatever happens path holds either the old content or the new.
func writeFile(path string, data []byte, verify func(data []byte) error) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".identity-*")
	if err != nil {
		return fmt.Errorf("identity: save: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	crash("created")
	if err = tmp.Chmod(0o600); err != nil {
		return fmt.Errorf("identity: save: %w", err)
	}
	if _, err = tmp.Write(data); err != nil {
		return fmt.Errorf("identity: save: %w", err)
	}
	if err = tmp.Sync(); err != nil {
		return fmt.Errorf("identity: save: %w", err)
	}
	if err = tmp.Close(); err != nil {
		return fmt.Errorf("identity: save: %w", err)
	}
	crash("written")
	if verify != nil {
		var got []byte
		if got, err = readFile(tmp.Name()); err != nil {
			return err
		}
		if err = verify(got); err != nil {
			return fmt.Errorf("%w: %w", ErrNotVerified, err)
		}
	}
	crash("verified")
	if err = os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("identity: save: %w", err)
	}
	crash("replaced")
	syncDir(filepath.Dir(path))
	return nil
}

// ErrNotVerified: a new identity file didn't open again, so it did not replace the old one.
var ErrNotVerified = errors.New("identity: the new file could not be opened again")

// syncDir makes a rename durable where directories can be synced (not on Windows). Best effort: the file itself is.
func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil { //nolint:gosec // the node's own data directory
		_ = d.Sync()
		_ = d.Close()
	}
}

// Load reads a version 1 identity file.
func Load(path string) (*Identity, error) {
	data, err := readFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(data)
}

func readFile(path string) ([]byte, error) {
	data, err := os.ReadFile(path) //nolint:gosec // path is the user's configured identity file
	if err != nil {
		return nil, fmt.Errorf("identity: load: %w", err)
	}
	return data, nil
}

// StoreKey is the 32-byte key that protects the node's local store (internal/store): HKDF-SHA256 of the seed with
// info "beluga/store/v1". The store is therefore exactly as protected as the identity file: encrypted at rest when
// the identity has a passphrase (file version 2), readable by whoever can read the identity otherwise.
func (i *Identity) StoreKey() ([]byte, error) {
	k, err := hkdf.Key(sha256.New, i.priv.Seed(), nil, "beluga/store/v1", 32)
	if err != nil {
		return nil, fmt.Errorf("identity: store key: %w", err)
	}
	return k, nil
}

// Seed returns a copy of the 32-byte secret seed. Only backups need it; never log it.
func (i *Identity) Seed() []byte { return i.priv.Seed() }
