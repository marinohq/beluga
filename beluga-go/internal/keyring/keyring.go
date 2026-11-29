// Package keyring finds the key that protects a node's data directory: a passphrase the user gave, or a random key in
// the operating system's keyring (Secret Service, macOS Keychain, Windows Credential Manager). ADR 0017.
package keyring

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sync/atomic"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/identity"
)

// Keyring stores one secret per account (a data directory).
type Keyring interface {
	Get(account string) (string, error) // ErrNotFound if there is none
	Set(account, secret string) error
	Delete(account string) error
}

// Errors. Their texts are for users.
var (
	ErrNotFound   = errors.New("keyring: no entry")
	ErrKeyMissing = errors.New("the key that protects your Beluga data isn't available. If this computer's keyring is " +
		"locked, unlock it and start again. If you set a passphrase yourself, start Beluga with it. Otherwise restore " +
		"from a backup into a new data folder. Your data was not changed")
	ErrIdentityMissing = errors.New("the data folder has contacts and messages but its identity file (identity.cbor) is " +
		"missing. Put it back, or restore from a backup into a new data folder. Nothing was changed")
	ErrOnlyCopy = errors.New("this key was made by Beluga and exists only in the keyring: without it your data can't be " +
		"opened. Set your own passphrase first (--remember-passphrase)")
	ErrUnavailable = errors.New("keyring: not available")
)

// Source says what protects the data directory.
type Source string

// The states a running node can be in (spec/local-api.md, node.info protection).
const (
	FromKeyring    Source = "keyring"
	FromPassphrase Source = "passphrase"
	None           Source = "none"
)

// Key is what a node opens its data directory with. Passphrase is empty for None.
type Key struct {
	Passphrase []byte
	Source     Source
	Available  bool // the keyring answered, so protecting the node with it can work
}

// timeout (nanoseconds) bounds one keyring call: a locked keyring may wait for a prompt nobody sees.
var timeout atomic.Int64

func init() { timeout.Store(int64(20 * time.Second)) }

func call[T any](fn func() (T, error)) (T, error) {
	type result struct {
		v   T
		err error
	}
	ch := make(chan result, 1)
	go func() {
		v, err := fn()
		ch <- result{v, err}
	}()
	select {
	case r := <-ch:
		return r.v, r.err
	case <-time.After(time.Duration(timeout.Load())):
		var zero T
		return zero, ErrUnavailable
	}
}

// idFile names, inside a data directory, the keyring entry of the key that Beluga made for it. The entry's account is
// this random ID and not the path, so a moved folder keeps its key, a new folder at an old path never takes the old
// one's, and a keyring call that completes late can't overwrite the key of another try. It also records that the user
// asked to protect the install, before the key is stored: see Resolve.
const idFile = "keyring.id"

var validID = regexp.MustCompile(`^beluga-[0-9a-f]{32}$`)

func readID(dir string) (string, bool) {
	b, err := os.ReadFile(filepath.Join(dir, idFile)) //nolint:gosec // inside the node's own data directory
	id := string(b)
	return id, err == nil && validID.MatchString(id)
}

// writeID writes the file so that it survives a crash, before anything depends on it.
func writeID(dir, id string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("keyring: %w", err)
	}
	f, err := os.CreateTemp(dir, ".keyring-*")
	if err != nil {
		return fmt.Errorf("keyring: %w", err)
	}
	_, err = f.WriteString(id)
	err = errors.Join(err, f.Sync(), f.Close())
	if err == nil {
		err = os.Rename(f.Name(), filepath.Join(dir, idFile))
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return fmt.Errorf("keyring: %w", err)
	}
	return nil
}

func dropID(dir string) { _ = os.Remove(filepath.Join(dir, idFile)) }

// NewKey makes a random key for dir, stores it in the keyring and reads it back. Only then is it safe to encrypt
// anything with it. If that fails nothing refers to the key any more, even if the keyring stores it later.
func NewKey(kr Keyring, dir string) ([]byte, error) {
	if kr == nil {
		return nil, ErrUnavailable
	}
	raw := make([]byte, 48)
	if _, err := rand.Read(raw); err != nil {
		return nil, fmt.Errorf("keyring: %w", err)
	}
	id, key := "beluga-"+hex.EncodeToString(raw[:16]), base64.RawURLEncoding.EncodeToString(raw[16:])
	if err := writeID(dir, id); err != nil {
		return nil, err
	}
	if _, err := call(func() (struct{}, error) { return struct{}{}, kr.Set(id, key) }); err != nil {
		dropID(dir)
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	got, err := get(kr, id)
	if err != nil || subtle.ConstantTimeCompare([]byte(got), []byte(key)) != 1 {
		Drop(kr, dir)
		return nil, fmt.Errorf("%w: the key could not be read back", ErrUnavailable)
	}
	return []byte(key), nil
}

// Drop removes a key that nothing was encrypted with. Best effort for the entry; nothing refers to it afterwards.
func Drop(kr Keyring, dir string) {
	id, ok := readID(dir)
	dropID(dir)
	if ok && kr != nil {
		_, _ = call(func() (struct{}, error) { return struct{}{}, kr.Delete(id) })
	}
}

// Remember stores the user's own passphrase for dir, under the folder's path.
func Remember(kr Keyring, dir string, passphrase []byte) error {
	account, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if kr == nil {
		return ErrUnavailable
	}
	_, err = call(func() (struct{}, error) { return struct{}{}, kr.Set(account, string(passphrase)) })
	return err
}

// Forget removes the passphrase that Remember stored for dir. A key that Beluga made is never forgotten while the
// identity is encrypted with it: it exists nowhere else.
func Forget(kr Keyring, dir string) error {
	account, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	_, err = get(kr, account)
	if errors.Is(err, ErrNotFound) {
		version, verr := identityVersion(dir)
		if _, made := readID(dir); made && (verr != nil || version == identity.FileVersionEncrypted) {
			return ErrOnlyCopy
		}
		return nil
	}
	if err != nil {
		return err
	}
	_, err = call(func() (struct{}, error) { return struct{}{}, kr.Delete(account) })
	return err
}

func get(kr Keyring, account string) (string, error) {
	if kr == nil {
		return "", ErrUnavailable
	}
	v, err := call(func() (string, error) { return kr.Get(account) })
	if err == nil && v == "" {
		err = ErrNotFound
	}
	return v, err
}

// identityVersion is the version of dir's identity file, 0 if there is none.
func identityVersion(dir string) (uint64, error) {
	data, err := os.ReadFile(filepath.Join(dir, "identity.cbor")) //nolint:gosec // inside the node's own data directory
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("identity: load: %w", err)
	}
	return identity.FileVersionOf(data)
}

// Resolve finds the key for dir before a node starts there. explicit is the passphrase the user gave, if any; it wins.
//
// A new install without one gets a random key in the keyring, without a question. If the keyring can't be used, the
// node starts unprotected, as before. An existing unprotected install is left alone, whatever the keyring holds, except
// to finish an identity.protect that was cut off (idFile and its key are there). A protected one whose key can't be found
// is an error that says what helps; nothing is written.
func Resolve(kr Keyring, dir string, explicit []byte) (Key, error) {
	version, err := identityVersion(dir)
	if err != nil {
		return Key{}, err
	}
	if version == 0 && HasData(dir) {
		return Key{}, ErrIdentityMissing
	}
	if len(explicit) > 0 {
		return Key{Passphrase: explicit, Source: FromPassphrase}, nil
	}
	err = ErrNotFound
	if id, ok := readID(dir); ok {
		var v string
		if v, err = get(kr, id); err == nil {
			return Key{Passphrase: []byte(v), Source: FromKeyring, Available: true}, nil
		}
	}
	if version == identity.FileVersionEncrypted {
		account, aerr := filepath.Abs(dir)
		if aerr != nil {
			return Key{}, aerr
		}
		if v, gerr := get(kr, account); gerr == nil { // the user's own passphrase (Remember)
			return Key{Passphrase: []byte(v), Source: FromKeyring, Available: true}, nil
		}
		return Key{}, ErrKeyMissing
	}
	if version != 0 {
		if errors.Is(err, ErrNotFound) { // is there a keyring at all?
			_, err = get(kr, idFile)
		}
		return Key{Source: None, Available: err == nil || errors.Is(err, ErrNotFound)}, nil
	}
	if !errors.Is(err, ErrNotFound) { // a key was made, and can't be read now: not a second one
		dropID(dir) // nothing is encrypted with it; the clear identity written next isn't an unfinished protect
		return Key{Source: None}, nil
	}
	key, err := NewKey(kr, dir)
	if err != nil {
		return Key{Source: None}, nil //nolint:nilerr // no usable keyring: unprotected, as before; node.info says so
	}
	return Key{Passphrase: key, Source: FromKeyring, Available: true}, nil
}

// HasData reports whether dir holds a node's data besides the identity.
func HasData(dir string) bool {
	for _, name := range []string{"beluga.db", "contacts.json"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return true
		}
	}
	return false
}
