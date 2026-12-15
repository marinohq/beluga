package store

import (
	"context"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/chacha20poly1305"
	_ "modernc.org/sqlite" // pure-Go SQLite driver, registered as "sqlite"
)

// DBFile is the store's SQLite database inside the data directory.
const DBFile = "beluga.db"

// ErrWrongKey means the database was sealed with another key: the data directory holds another identity's store.
var ErrWrongKey = errors.New("store: the database does not belong to this identity")

// Every row is sealed with ChaCha20-Poly1305 (no custom crypto). Lookup columns are HMAC-SHA256 values, so the file
// shows no public keys, message IDs or invite secrets. What it does show: how many contacts, invites and messages
// there are, their order, which messages are still pending, how many were deleted, of how many received files the sender may
// not know, and how many broken transfers wait to resume (docs/threat-model.md).
const schema = `
CREATE TABLE IF NOT EXISTS meta (k TEXT PRIMARY KEY, v BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS contacts (id BLOB PRIMARY KEY, sealed BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS invites (id BLOB PRIMARY KEY, sealed BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS kv (k BLOB PRIMARY KEY, sealed BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS messages (
	seq INTEGER PRIMARY KEY AUTOINCREMENT,
	conv BLOB NOT NULL,
	mid BLOB NOT NULL,
	pending INTEGER NOT NULL,
	sealed BLOB NOT NULL,
	UNIQUE (conv, mid)
);
CREATE TABLE IF NOT EXISTS deleted (
	seq INTEGER PRIMARY KEY AUTOINCREMENT,
	conv BLOB NOT NULL,
	mid BLOB NOT NULL,
	UNIQUE (conv, mid)
);
CREATE TABLE IF NOT EXISTS unheard (
	seq INTEGER PRIMARY KEY AUTOINCREMENT,
	conv BLOB NOT NULL,
	fid BLOB NOT NULL,
	sealed BLOB NOT NULL,
	UNIQUE (conv, fid)
);
CREATE TABLE IF NOT EXISTS events (
	seq INTEGER PRIMARY KEY AUTOINCREMENT,
	conv BLOB NOT NULL,
	eid BLOB NOT NULL,
	kind INTEGER NOT NULL,
	sealed BLOB NOT NULL,
	UNIQUE (conv, eid)
);
CREATE TABLE IF NOT EXISTS orphans (
	seq INTEGER PRIMARY KEY AUTOINCREMENT,
	conv BLOB NOT NULL,
	target BLOB NOT NULL,
	at INTEGER NOT NULL,
	sealed BLOB NOT NULL
);
CREATE TABLE IF NOT EXISTS partials (
	conv BLOB NOT NULL,
	fid BLOB NOT NULL,
	sealed BLOB NOT NULL,
	PRIMARY KEY (conv, fid)
);
CREATE INDEX IF NOT EXISTS events_conv ON events (conv, seq);
CREATE INDEX IF NOT EXISTS orphans_target ON orphans (conv, target);
CREATE INDEX IF NOT EXISTS deleted_conv ON deleted (conv, seq);
CREATE INDEX IF NOT EXISTS messages_conv ON messages (conv, seq);
CREATE INDEX IF NOT EXISTS messages_pending ON messages (pending) WHERE pending = 1;
`

const schemaVersion = 1

// keys are the store's two subkeys, derived from the key the node passes in (identity.StoreKey).
type keys struct {
	sealKey  []byte // ChaCha20-Poly1305
	indexKey []byte // HMAC-SHA256 for lookup columns
}

func deriveKeys(key []byte) (keys, error) {
	if len(key) != 32 {
		return keys{}, errors.New("store: key must be 32 bytes")
	}
	seal, err := hkdf.Key(sha256.New, key, nil, "beluga/store/seal", 32)
	if err != nil {
		return keys{}, fmt.Errorf("store: %w", err)
	}
	index, err := hkdf.Key(sha256.New, key, nil, "beluga/store/index", 32)
	if err != nil {
		return keys{}, fmt.Errorf("store: %w", err)
	}
	return keys{sealKey: seal, indexKey: index}, nil
}

// lookup is the HMAC that stands in for a key in a lookup column. kind separates the namespaces.
func (k keys) lookup(kind string, b []byte) []byte {
	m := hmac.New(sha256.New, k.indexKey)
	m.Write([]byte(kind))
	m.Write([]byte{0})
	m.Write(b)
	return m.Sum(nil)
}

// seal returns nonce ‖ ChaCha20-Poly1305(plain), bound to ad (table and row), so a row cannot be moved elsewhere.
func (k keys) seal(plain, ad []byte) ([]byte, error) {
	aead, err := chacha20poly1305.New(k.sealKey)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	nonce := make([]byte, aead.NonceSize(), aead.NonceSize()+len(plain)+aead.Overhead())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("store: nonce: %w", err)
	}
	return aead.Seal(nonce, nonce, plain, ad), nil
}

func (k keys) open(sealed, ad []byte) ([]byte, error) {
	aead, err := chacha20poly1305.New(k.sealKey)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	if len(sealed) < aead.NonceSize()+aead.Overhead() {
		return nil, ErrWrongKey
	}
	plain, err := aead.Open(nil, sealed[:aead.NonceSize()], sealed[aead.NonceSize():], ad)
	if err != nil {
		return nil, ErrWrongKey
	}
	return plain, nil
}

func ad(table string, id []byte) []byte { return append([]byte(table+":"), id...) }

// openDB opens (or creates, mode 0600) the database and checks that it was sealed with these keys.
func openDB(ctx context.Context, dir string, k keys) (*sql.DB, error) {
	path := filepath.Join(dir, DBFile)
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600) //nolint:gosec // inside the node's own data dir
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	_ = f.Close()
	if err := os.Chmod(path, 0o600); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	// WAL with synchronous=NORMAL: a commit appends to beluga.db-wal without an fsync, so a chat message no longer
	// waits for the disk (the rollback journal's fsyncs capped a node at ~180 messages/s). A power cut can lose the
	// last commits but never corrupts the file; a lost outgoing message is still pending at its sender, and a resent
	// one is deduplicated (ADR 0013). secure_delete overwrites deleted rows in the database; until a checkpoint the WAL
	// may still hold them, sealed like every row. SQLite gives -wal and -shm the database file's mode (0600).
	// The path is part of a URI: these three would end it or be decoded, and SQLite would open another file.
	uri := strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23").Replace(path)
	db, err := sql.Open("sqlite", "file:"+uri+
		"?_pragma=busy_timeout(5000)&_pragma=secure_delete(1)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)")
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx, schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: schema: %w", err)
	}
	if err := checkKey(ctx, db, k); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

// checkKey writes a sealed marker on first use and verifies it afterwards.
func checkKey(ctx context.Context, db *sql.DB, k keys) error {
	var v []byte
	err := db.QueryRowContext(ctx, `SELECT v FROM meta WHERE k = 'check'`).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		sealed, err := k.seal([]byte("beluga-store"), []byte("meta:check"))
		if err != nil {
			return err
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO meta (k, v) VALUES ('check', ?), ('schema', ?)`, sealed,
			[]byte{schemaVersion}); err != nil {
			return fmt.Errorf("store: %w", err)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}
	if _, err := k.open(v, []byte("meta:check")); err != nil {
		return ErrWrongKey
	}
	return nil
}
