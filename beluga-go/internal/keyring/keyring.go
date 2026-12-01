// Package keyring finds the key that protects a node's data directory: a passphrase the user gave, or a random key in
// the operating system's keyring (Secret Service, macOS Keychain, Windows Credential Manager). ADR 0017.
package keyring

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/identity"
)

// Keyring stores one secret per account (a data directory). Its own calls may ask the user to unlock it.
type Keyring interface {
	Get(account string) (string, error) // ErrNotFound if there is none
	Set(account, secret string) error
	Delete(account string) error
	// Durable finds the place in this keyring that a key nobody else has can be trusted to: it is known to survive a
	// logout, and it is unlocked now. Otherwise an ErrUnavailable. It never asks the user anything.
	Durable() (Store, error)
}

// Store is the one place that Durable found. Its calls reach that place or fail, whatever the keyring's default is by
// then, and never ask the user anything.
type Store interface {
	Get(account string) (string, error) // ErrNotFound if there is none
	Set(account, secret string) error
	Delete(account string) error
	Close() error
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
	Available  bool // a key can be kept in the keyring safely (Durable), so protecting the node with it can work
}

// timeout (nanoseconds) bounds all keyring calls of one operation together (a start, a protect): a locked keyring may
// wait for an answer that nobody gives. An app that starts belugad waits 30 s (client.EnsureNode), so it must be less.
var timeout atomic.Int64

func init() { timeout.Store(int64(20 * time.Second)) }

// Budget is the time that the keyring calls of one operation have together. Nested budgets don't add up.
func Budget(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, time.Duration(timeout.Load()))
}

// call runs fn until ctx ends: its time is up (ErrUnavailable), or the program is stopping (context.Canceled). fn itself
// can't be stopped; what it does after that must not matter.
func call[T any](ctx context.Context, fn func() (T, error)) (T, error) {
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
	case <-ctx.Done():
		var zero T
		return zero, fmt.Errorf("%w: %w", ErrUnavailable, ctx.Err())
	}
}

// stopping reports whether ctx was cancelled, and not just out of time.
func stopping(ctx context.Context) bool { return errors.Is(ctx.Err(), context.Canceled) }

// idFile names, inside a data directory, the keyring entry of the key that Beluga made for it. The entry's account is
// this random ID and not the path, so a moved folder keeps its key, a new folder at an old path never takes the old
// one's, and a keyring call that completes late can't overwrite the key of another try. It also records that the user
// asked to protect the install, before the key is stored: see Resolve.
const idFile = "keyring.id"

var validID = regexp.MustCompile(`^beluga-[0-9a-f]{32}$`)

func readID(dir string) (string, bool) {
	path := filepath.Join(dir, idFile)
	if fi, err := os.Stat(path); err != nil || !fi.Mode().IsRegular() || fi.Size() > 64 { // a pipe would block the start
		return "", false
	}
	b, err := os.ReadFile(path) //nolint:gosec // inside the node's own data directory
	id := string(b)
	return id, err == nil && validID.MatchString(id)
}

// syncFile is replaced by a test.
var syncFile = (*os.File).Sync

// writeID writes the file so that it survives a crash, before anything depends on it.
func writeID(dir, id string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("keyring: %w", err)
	}
	dropTemps(dir)
	f, err := os.CreateTemp(dir, ".keyring-*")
	if err != nil {
		return fmt.Errorf("keyring: %w", err)
	}
	_, err = f.WriteString(id)
	err = errors.Join(err, syncFile(f), f.Close())
	if err == nil {
		err = os.Rename(f.Name(), filepath.Join(dir, idFile))
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return fmt.Errorf("keyring: %w", err)
	}
	return nil
}

// tempAge is how old a temporary file of writeID is when nobody is writing it any more.
const tempAge = 24 * time.Hour

// dropTemps removes what a crash left of writeID. Nothing refers to the ID in such a file, and no key was made for it: the
// key is stored after the rename. A file with anything else in it stays.
func dropTemps(dir string) {
	des, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, de := range des {
		if !strings.HasPrefix(de.Name(), ".keyring-") {
			continue
		}
		name := filepath.Join(dir, de.Name())
		fi, err := os.Lstat(name)
		if err != nil || !fi.Mode().IsRegular() || fi.Size() > 64 || time.Since(fi.ModTime()) < tempAge {
			continue
		}
		if b, err := os.ReadFile(name); err == nil && (len(b) == 0 || validID.Match(b)) { //nolint:gosec // as above
			_ = os.Remove(name)
		}
	}
}

func dropID(dir string) { _ = os.Remove(filepath.Join(dir, idFile)) }

// durable is kr.Durable within the time limit. The caller closes the store.
func durable(ctx context.Context, kr Keyring) (Store, error) {
	if kr == nil {
		return nil, ErrUnavailable
	}
	return call(ctx, kr.Durable)
}

// NewKey makes a random key for dir, stores it where it is known to last (Keyring.Durable) and reads it back from
// there. Only then is it safe to encrypt anything with it. If that fails nothing refers to the key any more, even if the
// keyring stores it later.
func NewKey(ctx context.Context, kr Keyring, dir string) ([]byte, error) {
	ctx, cancel := Budget(ctx)
	defer cancel()
	st, err := durable(ctx, kr)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	defer func() { _ = st.Close() }()
	return newKey(ctx, st, dir)
}

func newKey(ctx context.Context, st Store, dir string) ([]byte, error) {
	raw := make([]byte, 48)
	if _, err := rand.Read(raw); err != nil {
		return nil, fmt.Errorf("keyring: %w", err)
	}
	id, key := "beluga-"+hex.EncodeToString(raw[:16]), base64.RawURLEncoding.EncodeToString(raw[16:])
	if err := writeID(dir, id); err != nil {
		return nil, err
	}
	if _, err := call(ctx, func() (struct{}, error) { return struct{}{}, st.Set(id, key) }); err != nil {
		dropID(dir)
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	got, err := get(ctx, st, id)
	if err != nil || subtle.ConstantTimeCompare([]byte(got), []byte(key)) != 1 {
		dropID(dir)
		_, _ = call(ctx, func() (struct{}, error) { return struct{}{}, st.Delete(id) })
		return nil, fmt.Errorf("%w: the key could not be read back", ErrUnavailable)
	}
	return []byte(key), nil
}

// Unrecord forgets in dir which entry its key is in: dir is encrypted with something else. The entry itself stays. A copy
// of the folder has the same record, and its data may need that key.
func Unrecord(dir string) { dropID(dir) }

// Drop removes the key that NewKey just made for dir, when nothing was encrypted with it after all, and only then: a key
// from an earlier time may be needed by a copy of the folder. Best effort for the entry; nothing refers to it afterwards.
func Drop(ctx context.Context, kr Keyring, dir string) {
	ctx, cancel := Budget(ctx)
	defer cancel()
	id, ok := readID(dir)
	dropID(dir)
	if !ok {
		return
	}
	if st, err := durable(ctx, kr); err == nil { // where NewKey put it, unless it was locked since: no question for this
		defer func() { _ = st.Close() }()
		_, _ = call(ctx, func() (struct{}, error) { return struct{}{}, st.Delete(id) })
	}
}

// Remember stores the user's own passphrase for dir, under the folder's path.
func Remember(ctx context.Context, kr Keyring, dir string, passphrase []byte) error {
	ctx, cancel := Budget(ctx)
	defer cancel()
	account, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if kr == nil {
		return ErrUnavailable
	}
	_, err = call(ctx, func() (struct{}, error) { return struct{}{}, kr.Set(account, string(passphrase)) })
	return err
}

// Forget removes the passphrase that Remember stored for dir. A key that Beluga made is never forgotten while the
// identity is encrypted with it: it exists nowhere else.
func Forget(ctx context.Context, kr Keyring, dir string) error {
	ctx, cancel := Budget(ctx)
	defer cancel()
	account, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if kr == nil {
		return ErrUnavailable
	}
	_, err = get(ctx, kr, account)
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
	_, err = call(ctx, func() (struct{}, error) { return struct{}{}, kr.Delete(account) })
	return err
}

func get(ctx context.Context, kr interface{ Get(string) (string, error) }, account string) (string, error) {
	v, err := call(ctx, func() (string, error) { return kr.Get(account) })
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
// When ctx is cancelled it returns ctx's error: a program that is stopping doesn't start in another way.
//
// A new install without one gets a random key in the keyring, without a question, if the keyring has a place known to
// last (Keyring.Durable). Otherwise the node starts unprotected, as before. An existing unprotected install is left alone,
// whatever the keyring holds, except to finish an identity.protect that was cut off (idFile and its key are there). None
// of that may make the keyring ask the user anything. A protected install opens with its key from any keyring, trusted or
// not, unlocked by the user if need be: its data can't be opened otherwise. If the key can't be found, the error says what
// helps; nothing is written.
func Resolve(ctx context.Context, kr Keyring, dir string, explicit []byte) (Key, error) {
	ctx, cancel := Budget(ctx)
	defer cancel()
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
	id, made := readID(dir)
	if version == identity.FileVersionEncrypted {
		return resolveProtected(ctx, kr, dir, id, made)
	}
	st, err := durable(ctx, kr)
	if stopping(ctx) {
		return Key{}, ctx.Err()
	}
	if err != nil {
		if version == 0 && made {
			dropID(dir) // nothing is encrypted with it; the clear identity written next isn't an unfinished protect
		}
		return Key{Source: None}, nil //nolint:nilerr // no keyring to rely on: unprotected, and node.info says so
	}
	defer func() { _ = st.Close() }()
	if made {
		v, gerr := get(ctx, st, id)
		if gerr == nil {
			return Key{Passphrase: []byte(v), Source: FromKeyring, Available: true}, nil
		}
		if stopping(ctx) {
			return Key{}, ctx.Err()
		}
		if version == 0 && !errors.Is(gerr, ErrNotFound) { // a key was made, and can't be read now: not a second one
			dropID(dir)
			return Key{Source: None}, nil
		}
	}
	if version != 0 {
		return Key{Source: None, Available: true}, nil
	}
	key, err := newKey(ctx, st, dir)
	if stopping(ctx) {
		return Key{}, ctx.Err()
	}
	if err != nil {
		return Key{Source: None}, nil //nolint:nilerr // as above
	}
	return Key{Passphrase: key, Source: FromKeyring, Available: true}, nil
}

// resolveProtected finds the key of an install that is encrypted already, wherever in the keyring it is. A key is used
// only if it opens the identity: a protect that was cut off may have left one that nothing was encrypted with.
func resolveProtected(ctx context.Context, kr Keyring, dir, id string, made bool) (Key, error) {
	if kr == nil {
		return Key{}, ErrKeyMissing
	}
	account, err := filepath.Abs(dir)
	if err != nil {
		return Key{}, err
	}
	accounts := []string{account} // the user's own passphrase (Remember)
	if made {
		accounts = []string{id, account}
	}
	for _, a := range accounts {
		v, err := get(ctx, kr, a)
		switch {
		case stopping(ctx):
			return Key{}, ctx.Err()
		case errors.Is(err, ErrNotFound):
			continue
		case err != nil: // locked and not answered, or the user said no: not the same question again
			return Key{}, ErrKeyMissing
		}
		_, err = identity.LoadWith(filepath.Join(dir, "identity.cbor"), []byte(v))
		if !errors.Is(err, identity.ErrPassphrase) { // another error is the node's to report
			return Key{Passphrase: []byte(v), Source: FromKeyring, Available: true}, nil
		}
	}
	return Key{}, ErrKeyMissing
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
