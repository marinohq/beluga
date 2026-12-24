package store

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"lukechampine.com/blake3"

	"github.com/marinohq/beluga/beluga-go/internal/discovery/invite"
	"github.com/marinohq/beluga/beluga-go/internal/identity"
)

// ErrNotFound is returned when no contact matches a reference.
var ErrNotFound = errors.New("store: no such contact")

// ErrAmbiguous is returned when a reference matches several contacts.
var ErrAmbiguous = errors.New("store: ambiguous contact")

// Contact is a peer the user has exchanged an invite with.
type Contact struct {
	Pub     []byte   `json:"-"`
	PubHex  string   `json:"pub"`
	Name    string   `json:"name"`
	Hints   []string `json:"hints"`
	AddedAt int64    `json:"added_at"`
	// Verified: the user compared the safety number (spec §1.2). Rows sealed before it existed read as false.
	Verified bool `json:"verified,omitempty"`
	// ReadSeq is the last message of the conversation that the user saw, by its place in the store (local only, never a
	// receipt). Nil in rows sealed before it existed.
	ReadSeq *int64 `json:"read_seq,omitempty"`
	// NameSuggested: the name came from the contact (invite or PROFILE, spec §5.5), so a newer one from them may replace
	// it. False once the user names the contact, and in rows sealed before it existed (their names stay).
	NameSuggested bool `json:"name_suggested,omitempty"`
	// The contact's profile picture (spec §5.5): a drawn Balu ("wave-3") or the hex BLAKE3 hash of a picture in the
	// store, at most one of them. ProfileVersion is the highest PROFILE version seen.
	Portrait       string `json:"portrait,omitempty"`
	Picture        string `json:"picture,omitempty"`
	ProfileVersion uint64 `json:"profile_version,omitempty"`
	// Lamport is the conversation's counter (spec §5.6); ReadL how far the contact said it read (READ).
	Lamport uint64 `json:"lamport,omitempty"`
	ReadL   uint64 `json:"read_l,omitempty"`
}

// NodeID returns SHA-256(pub).
func (c *Contact) NodeID() [32]byte {
	id, _ := identity.NodeIDOf(c.Pub) //nolint:errcheck // Pub is validated on insert and load
	return id
}

// Short is the display form of the contact's NodeID.
func (c *Contact) Short() string { return identity.Short(c.NodeID()) }

// Public is the API view (hints are peer addresses, so they stay out of it).
func (c *Contact) Public() map[string]any {
	id := c.NodeID()
	return map[string]any{
		"node_id": hex.EncodeToString(id[:]), "short": c.Short(), "name": c.Name, "verified": c.Verified,
		"portrait": c.Portrait, "picture": c.Picture,
	}
}

// Store keeps contacts, pending invites, the profile and message history in an SQLite database in dir, every row
// sealed with a key derived from the identity (see db.go). Contacts, invites and the profile are also held in memory.
type Store struct {
	dir string
	db  *sql.DB
	k   keys

	mu         sync.Mutex
	maxDeleted int                 // deleted messages remembered per conversation; tests lower it
	contacts   map[string]*Contact // guarded by mu; key is the hex public key
	unread     map[string]int      // guarded by mu; counts by contact, dropped when they may have changed
	invites    []*invite.Invite    // guarded by mu
	used       []usedInvite        // guarded by mu; redeemed invites, until they expire (Redeem)
	profile    profile             // guarded by mu
	settings   Settings            // guarded by mu
	adding     []Adding            // guarded by mu; invites this node is still redeeming (adding.go)
}

// Settings are this node's local preferences, kept in the store so they survive restarts. Nothing here is sent to
// anyone.
type Settings struct {
	// Nearby: the user turned Bluetooth nearby mode on (nearby.set, spec/local-api.md).
	Nearby bool `json:"nearby,omitempty"`
	// BackupAtMS is when the last backup was exported (0: never).
	BackupAtMS int64 `json:"backup_at_ms,omitempty"`
	// Receipts: the user turned read receipts on (off by default, ADR 0019). This one is shown to contacts, as READ.
	Receipts bool `json:"receipts,omitempty"`
}

// profile is this node's own display name, sent to contacts on first contact (spec §5.1), and its picture (§5.5).
type profile struct {
	Name     string `json:"name"`
	Portrait string `json:"portrait,omitempty"`
	Picture  string `json:"picture,omitempty"` // hex BLAKE3 of a picture row
	Version  uint64 `json:"version,omitempty"` // changes so far; PROFILE sends Version+1
}

// Profile is this node's own profile as PROFILE sends it (spec §5.5).
type Profile struct {
	Name, Portrait string
	Picture        []byte // BLAKE3-256 of the picture, or empty
	Version        uint64
}

// Open loads (or creates) the store in dir. key is identity.StoreKey. Contacts, invites and the profile left in JSON
// files by earlier versions are moved into the database, and the JSON files are removed.
func Open(ctx context.Context, dir string, key []byte) (*Store, error) {
	k, err := deriveKeys(key)
	if err != nil {
		return nil, err
	}
	db, err := openDB(ctx, dir, k)
	if err != nil {
		return nil, err
	}
	s := &Store{dir: dir, db: db, k: k, contacts: map[string]*Contact{}, unread: map[string]int{}, maxDeleted: maxDeletedMarks}
	if err := s.load(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := s.migrateJSON(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := s.markUpgraded(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := s.dropExpired(ctx, time.Now()); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

func (s *Store) load(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `SELECT id, sealed FROM contacts`)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, sealed []byte
		if err := rows.Scan(&id, &sealed); err != nil {
			return fmt.Errorf("store: %w", err)
		}
		var c Contact
		if err := s.openJSON("contacts", id, sealed, &c); err != nil {
			return err
		}
		pub, err := hex.DecodeString(c.PubHex)
		if err != nil || len(pub) != 32 || !hmac.Equal(s.k.lookup("contact", pub), id) {
			return ErrWrongKey
		}
		c.Pub = pub
		s.contacts[c.PubHex] = &c
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	irows, err := s.db.QueryContext(ctx, `SELECT id, sealed FROM invites`)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}
	defer func() { _ = irows.Close() }()
	for irows.Next() {
		var id, sealed []byte
		if err := irows.Scan(&id, &sealed); err != nil {
			return fmt.Errorf("store: %w", err)
		}
		var uri string
		if err := s.openJSON("invites", id, sealed, &uri); err != nil {
			return err
		}
		inv, err := invite.Parse(uri)
		if err != nil {
			return fmt.Errorf("store: invite: %w", err)
		}
		s.invites = append(s.invites, inv)
	}
	if err := irows.Err(); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	if err := s.loadKV(ctx, "profile", &s.profile); err != nil {
		return err
	}
	if err := s.loadKV(ctx, "settings", &s.settings); err != nil {
		return err
	}
	if err := s.loadKV(ctx, "used_invites", &s.used); err != nil {
		return err
	}
	return s.loadKV(ctx, "adding", &s.adding)
}

// loadKV reads the sealed kv row name into v; a missing row leaves v as it is.
func (s *Store) loadKV(ctx context.Context, name string, v any) error {
	id := s.k.lookup("kv", []byte(name))
	var sealed []byte
	switch err := s.db.QueryRowContext(ctx, `SELECT sealed FROM kv WHERE k = ?`, id).Scan(&sealed); {
	case errors.Is(err, sql.ErrNoRows):
		return nil
	case err != nil:
		return fmt.Errorf("store: %w", err)
	default:
		return s.openJSON("kv", id, sealed, v)
	}
}

// saveKVLocked seals v into the kv row name. s.mu must be held.
func (s *Store) saveKVLocked(ctx context.Context, name string, v any) error {
	id := s.k.lookup("kv", []byte(name))
	sealed, err := s.sealJSON("kv", id, v)
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO kv (k, sealed) VALUES (?, ?)`, id, sealed); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	return nil
}

func (s *Store) sealJSON(table string, id []byte, v any) ([]byte, error) {
	return s.sealJSONWith(ad(table, id), v)
}

func (s *Store) sealJSONWith(rowAD []byte, v any) ([]byte, error) {
	plain, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	return s.k.seal(plain, rowAD)
}

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }

func (s *Store) openJSON(table string, id, sealed []byte, v any) error {
	return s.openJSONWith(ad(table, id), sealed, v)
}

func (s *Store) openJSONWith(rowAD, sealed []byte, v any) error {
	plain, err := s.k.open(sealed, rowAD)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(plain, v); err != nil {
		return fmt.Errorf("store: row: %w", err)
	}
	return nil
}

// migrateJSON moves contacts.json, invites.json and profile.json (the format before the database) into the
// database, then removes them. Removing a file does not scrub the disk.
func (s *Store) migrateJSON(ctx context.Context) error {
	var cs []*Contact
	if err := readJSON(filepath.Join(s.dir, "contacts.json"), &cs); err != nil {
		return err
	}
	for _, c := range cs {
		pub, err := hex.DecodeString(c.PubHex)
		if err != nil || len(pub) != 32 {
			return errors.New("store: bad contact key in contacts.json")
		}
		c.Pub = pub
		if err := s.Put(ctx, *c); err != nil {
			return err
		}
	}
	var uris []string
	if err := readJSON(filepath.Join(s.dir, "invites.json"), &uris); err != nil {
		return err
	}
	for _, u := range uris {
		inv, err := invite.Parse(u)
		if err != nil {
			return fmt.Errorf("store: invites.json: %w", err)
		}
		if err := s.AddInvite(ctx, inv); err != nil {
			return err
		}
	}
	var p profile
	if err := readJSON(filepath.Join(s.dir, "profile.json"), &p); err != nil {
		return err
	}
	if p.Name != "" {
		if err := s.SetProfileName(ctx, p.Name); err != nil {
			return err
		}
	}
	for _, f := range []string{"contacts.json", "invites.json", "profile.json"} {
		if err := os.Remove(filepath.Join(s.dir, f)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("store: %w", err)
		}
	}
	return nil
}

func readJSON(path string, v any) error {
	data, err := os.ReadFile(path) //nolint:gosec // path is inside the node's data dir
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("store: %s: %w", filepath.Base(path), err)
	}
	return nil
}

func (s *Store) saveContactLocked(ctx context.Context, c *Contact) error {
	id := s.k.lookup("contact", c.Pub)
	sealed, err := s.sealJSON("contacts", id, c)
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO contacts (id, sealed) VALUES (?, ?)`, id, sealed); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	return nil
}

// saveInvitesLocked rewrites the invites table with the unexpired invites.
func (s *Store) saveInvitesLocked(ctx context.Context, now time.Time) (err error) {
	live := s.invites[:0]
	for _, inv := range s.invites {
		if !inv.Expired(now) {
			live = append(live, inv)
		}
	}
	s.invites = live
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	if _, err = tx.ExecContext(ctx, `DELETE FROM invites`); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	for _, inv := range live {
		u, err := inv.URI()
		if err != nil {
			return err
		}
		id := s.k.lookup("invite", inv.Secret)
		sealed, err := s.sealJSON("invites", id, u)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO invites (id, sealed) VALUES (?, ?)`, id, sealed); err != nil {
			return fmt.Errorf("store: %w", err)
		}
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	return nil
}

// Contacts returns a snapshot ordered by AddedAt.
func (s *Store) Contacts() []Contact {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Contact, 0, len(s.contacts))
	for _, c := range s.contacts {
		out = append(out, *c)
	}
	slices.SortFunc(out, func(a, b Contact) int { return int(a.AddedAt - b.AddedAt) })
	return out
}

// Get returns the contact with public key pub.
func (s *Store) Get(pub []byte) (Contact, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.contacts[hex.EncodeToString(pub)]
	if !ok {
		return Contact{}, false
	}
	return *c, true
}

// IsContact reports whether pub belongs to a contact.
func (s *Store) IsContact(pub []byte) bool {
	_, ok := s.Get(pub)
	return ok
}

// Put inserts or updates a contact. On update, an empty name and a zero AddedAt keep the existing values, and
// Verified stays set, so redeeming a fresh invite never renames or unverifies a contact. A new contact without a name is named by its short ID.
func (s *Store) Put(ctx context.Context, c Contact) error {
	if len(c.Pub) != 32 {
		return errors.New("store: contact key must be 32 bytes")
	}
	c.PubHex = hex.EncodeToString(c.Pub)
	if c.Hints == nil {
		c.Hints = []string{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if old, ok := s.contacts[c.PubHex]; ok {
		if c.Name == "" {
			c.Name = old.Name
		}
		if c.AddedAt == 0 {
			c.AddedAt = old.AddedAt
		}
		c.Verified = c.Verified || old.Verified
		c.ReadSeq = old.ReadSeq
		if c.Name == old.Name {
			c.NameSuggested = c.NameSuggested || old.NameSuggested
		}
		c.Portrait, c.Picture, c.ProfileVersion = old.Portrait, old.Picture, old.ProfileVersion
		c.Lamport, c.ReadL = old.Lamport, old.ReadL
	} else {
		c.ReadSeq = new(int64)
	}
	if c.Name == "" {
		c.Name = c.Short()
	}
	if c.AddedAt == 0 {
		c.AddedAt = time.Now().Unix()
	}
	s.contacts[c.PubHex] = &c
	return s.saveContactLocked(ctx, &c)
}

// ProfileName is this node's display name ("" when unset).
func (s *Store) ProfileName() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.profile.Name
}

// SetProfileName stores this node's display name.
func (s *Store) SetProfileName(ctx context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if name != s.profile.Name {
		s.profile.Version++
	}
	s.profile.Name = name
	return s.saveKVLocked(ctx, "profile", s.profile)
}

// Profile returns this node's own profile.
func (s *Store) Profile() Profile {
	s.mu.Lock()
	defer s.mu.Unlock()
	pic, _ := hex.DecodeString(s.profile.Picture) //nolint:errcheck // written by SetPicture only
	// Version counts changes; the wire version starts at 1 (spec §5.5), also for profiles stored before it existed.
	return Profile{Name: s.profile.Name, Portrait: s.profile.Portrait, Picture: pic, Version: s.profile.Version + 1}
}

// SetPicture makes portrait (a drawn Balu) or data (a prepared picture) this node's profile picture, or neither when
// both are empty. The previous picture's row goes. It reports whether anything changed.
func (s *Store) SetPicture(ctx context.Context, portrait string, data []byte) (bool, error) {
	hash := ""
	if len(data) > 0 {
		hash = PictureHash(data)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if portrait == s.profile.Portrait && hash == s.profile.Picture {
		return false, nil
	}
	if hash != "" {
		if err := s.savePictureLocked(ctx, hash, data); err != nil {
			return false, err
		}
	}
	old := s.profile.Picture
	s.profile.Portrait, s.profile.Picture = portrait, hash
	s.profile.Version++
	if err := s.saveKVLocked(ctx, "profile", s.profile); err != nil {
		return false, err
	}
	s.dropPictureLocked(ctx, old)
	return true, nil
}

// PictureHash is the hex BLAKE3-256 of a picture, its name in the store and on the wire.
func PictureHash(data []byte) string {
	h := blake3.Sum256(data)
	return hex.EncodeToString(h[:])
}

// Picture returns the picture with this hex hash, if the store has it.
func (s *Store) Picture(ctx context.Context, hash string) ([]byte, bool) {
	if hash == "" {
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var data []byte
	if err := s.loadKV(ctx, "picture/"+hash, &data); err != nil || len(data) == 0 {
		return nil, false
	}
	return data, true
}

func (s *Store) savePictureLocked(ctx context.Context, hash string, data []byte) error {
	return s.saveKVLocked(ctx, "picture/"+hash, data)
}

// dropPictureLocked deletes a picture row nobody uses any more: not this node's, not a contact's.
func (s *Store) dropPictureLocked(ctx context.Context, hash string) {
	if hash == "" || hash == s.profile.Picture {
		return
	}
	for _, c := range s.contacts {
		if c.Picture == hash {
			return
		}
	}
	id := s.k.lookup("kv", []byte("picture/"+hash))
	_, _ = s.db.ExecContext(ctx, `DELETE FROM kv WHERE k = ?`, id)
}

// SetContactProfile applies a contact's PROFILE (spec §5.5) if its version is newer than the last one seen: the
// portrait or picture hash, and the name while the contact's name is the one they suggested. data is the picture, when
// the caller has fetched it. It returns the contact and whether anything a user sees changed.
func (s *Store) SetContactProfile(ctx context.Context, pub []byte, p Profile, data []byte) (Contact, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.contacts[hex.EncodeToString(pub)]
	if !ok {
		return Contact{}, false, ErrNotFound
	}
	if p.Version <= c.ProfileVersion {
		return *c, false, nil
	}
	hash := hex.EncodeToString(p.Picture)
	if hash != "" && len(data) > 0 {
		if err := s.savePictureLocked(ctx, hash, data); err != nil {
			return Contact{}, false, err
		}
	}
	before := *c
	c.ProfileVersion = p.Version
	c.Portrait, c.Picture = p.Portrait, hash
	if (c.NameSuggested || c.Name == c.Short()) && p.Name != "" {
		if name := s.uniqueNameLocked(p.Name, pub); name != c.Name {
			c.Name, c.NameSuggested = name, true
		}
	}
	if err := s.saveContactLocked(ctx, c); err != nil {
		*c = before
		return Contact{}, false, err
	}
	if before.Picture != c.Picture {
		s.dropPictureLocked(ctx, before.Picture)
	}
	changed := before.Name != c.Name || before.Portrait != c.Portrait || before.Picture != c.Picture
	return *c, changed, nil
}

// Settings returns this node's local preferences.
func (s *Store) Settings() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings
}

// SetNearby records whether the user wants nearby mode on.
func (s *Store) SetNearby(ctx context.Context, on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.settings.Nearby = on
	return s.saveKVLocked(ctx, "settings", s.settings)
}

// SetBackupAt records when a backup was exported.
func (s *Store) SetBackupAt(ctx context.Context, t time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.settings.BackupAtMS = t.UnixMilli()
	return s.saveKVLocked(ctx, "settings", s.settings)
}

// ErrNameTaken is returned when a rename would give two contacts the same name.
var ErrNameTaken = errors.New("store: another contact has that name")

// Rename gives a contact a new local name (nobody else sees it) and returns the updated contact. The name must not
// belong to another contact, so names stay usable as references.
func (s *Store) Rename(ctx context.Context, pub []byte, name string) (Contact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := hex.EncodeToString(pub)
	c, ok := s.contacts[k]
	if !ok {
		return Contact{}, ErrNotFound
	}
	for other, o := range s.contacts {
		if other != k && o.Name == name {
			return Contact{}, ErrNameTaken
		}
	}
	c.Name, c.NameSuggested = name, false
	return *c, s.saveContactLocked(ctx, c)
}

// UniqueName returns name, or "name 2", "name 3"… if another contact already has it, so names stay usable as
// references. An empty name stays empty.
func (s *Store) UniqueName(name string, pub []byte) string {
	if name == "" {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.uniqueNameLocked(name, pub)
}

// uniqueNameLocked is UniqueName with s.mu held.
func (s *Store) uniqueNameLocked(name string, pub []byte) string {
	self := hex.EncodeToString(pub)
	taken := func(n string) bool {
		for k, c := range s.contacts {
			if k != self && c.Name == n {
				return true
			}
		}
		return false
	}
	out := name
	for i := 2; taken(out); i++ {
		out = fmt.Sprintf("%s %d", name, i)
	}
	return out
}

// SetHints replaces a contact's hints with the set it sent about itself (HINTS, spec §5.2), and reports whether
// they changed. Hints for a non-contact are ignored.
func (s *Store) SetHints(ctx context.Context, pub []byte, hints []string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.contacts[hex.EncodeToString(pub)]
	if !ok || len(hints) == 0 {
		return false, nil
	}
	hints = slices.Clone(hints[:min(len(hints), MaxHints)])
	if slices.Equal(hints, c.Hints) {
		return false, nil
	}
	c.Hints = hints
	return true, s.saveContactLocked(ctx, c)
}

// SetVerified records whether the user compared a contact's safety number, and returns the updated contact.
func (s *Store) SetVerified(ctx context.Context, pub []byte, verified bool) (Contact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.contacts[hex.EncodeToString(pub)]
	if !ok {
		return Contact{}, errors.New("store: no such contact")
	}
	c.Verified = verified
	return *c, s.saveContactLocked(ctx, c)
}

// Remove deletes a contact and its whole conversation (history and pending messages) in one transaction. With
// secure_delete the rows are overwritten in the database file (the WAL may hold them, sealed, until a checkpoint).
func (s *Store) Remove(ctx context.Context, pub []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := hex.EncodeToString(pub)
	if _, ok := s.contacts[k]; !ok {
		return errors.New("store: no such contact")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM contacts WHERE id = ?`, s.k.lookup("contact", pub)); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM messages WHERE conv = ?`, s.k.lookup("conv", pub)); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM deleted WHERE conv = ?`, s.k.lookup("conv", pub)); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM unheard WHERE conv = ?`, s.k.lookup("conv", pub)); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM partials WHERE conv = ?`, s.k.lookup("conv", pub)); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM events WHERE conv = ?`, s.k.lookup("conv", pub)); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM orphans WHERE conv = ?`, s.k.lookup("conv", pub)); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	delete(s.unread, k)
	delete(s.contacts, k)
	// A removed contact returns only with a new invite, not by redeeming the one it already used again.
	if n := len(s.used); n > 0 {
		if s.used = slices.DeleteFunc(s.used, func(u usedInvite) bool { return bytes.Equal(u.Pub, pub) }); len(s.used) < n {
			return s.saveUsedLocked(ctx, time.Now())
		}
	}
	return nil
}

// MaxHints caps the addresses kept per contact (the INVITE_REDEEM limit, spec §5).
const MaxHints = 16

// UpdateHints replaces a contact's libp2p hints (those starting with "/") with fresh, and keeps its other hints
// (Python host:port, bt:, relay:) after them, up to MaxHints. It writes only when something changed and reports
// whether it did. Unknown keys are ignored: only contacts' addresses are kept.
func (s *Store) UpdateHints(ctx context.Context, pub []byte, fresh []string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.contacts[hex.EncodeToString(pub)]
	if !ok || len(fresh) == 0 {
		return false, nil
	}
	next := make([]string, 0, MaxHints)
	for _, h := range fresh {
		if len(next) < MaxHints && !slices.Contains(next, h) {
			next = append(next, h)
		}
	}
	for _, h := range c.Hints {
		if !strings.HasPrefix(h, "/") && len(next) < MaxHints && !slices.Contains(next, h) {
			next = append(next, h)
		}
	}
	if slices.Equal(next, c.Hints) {
		return false, nil
	}
	c.Hints = next
	return true, s.saveContactLocked(ctx, c)
}

// Find looks a contact up by exact name, or by a NodeID hex prefix of at least 4 characters.
func (s *Store) Find(ref string) (Contact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var byName []*Contact
	for _, c := range s.contacts {
		if c.Name == ref {
			byName = append(byName, c)
		}
	}
	if len(byName) == 1 {
		return *byName[0], nil
	}
	low := strings.ToLower(ref)
	if len(low) >= 4 {
		var byID []*Contact
		for _, c := range s.contacts {
			id := c.NodeID()
			if strings.HasPrefix(hex.EncodeToString(id[:]), low) {
				byID = append(byID, c)
			}
		}
		switch len(byID) {
		case 1:
			return *byID[0], nil
		case 0:
		default:
			return Contact{}, fmt.Errorf("%w %q", ErrAmbiguous, ref)
		}
	}
	return Contact{}, fmt.Errorf("%w %q", ErrNotFound, ref)
}

// AddInvite records a pending invite.
func (s *Store) AddInvite(ctx context.Context, inv *invite.Invite) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.invites = append(s.invites, inv)
	return s.saveInvitesLocked(ctx, time.Now())
}

// HasLiveInvite reports whether an invite made here can still be redeemed.
func (s *Store) HasLiveInvite(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(s.invites, func(inv *invite.Invite) bool { return !inv.Expired(now) })
}

// usedInvite is an invite made here that pub redeemed. It is kept until the invite expires, so the same Beluga can
// redeem it again when INVITE_RESULT never reached it (a dropped connection, a closed app, a tor circuit that broke):
// otherwise the inviter would have the contact and the invitee would not, and only a new invite could repair it.
type usedInvite struct {
	Secret []byte `json:"secret"`
	Pub    []byte `json:"pub"`
	Exp    uint64 `json:"exp"` // seconds since 1970, as invite.Invite.Exp
}

func (u usedInvite) expired(now time.Time) bool { return uint64(now.Unix()) >= u.Exp } //nolint:gosec // now is after 1970

// Redeem consumes an unexpired invite with this secret for the Beluga with key pub. An invite pub already redeemed
// answers true again until it expires; for anyone else a used invite stays used. Every secret is compared in
// constant time.
func (s *Store) Redeem(ctx context.Context, secret, pub []byte, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	match := -1
	for i, inv := range s.invites {
		if subtle.ConstantTimeCompare(inv.Secret, secret) == 1 && !inv.Expired(now) {
			match = i
		}
	}
	if match < 0 {
		again := false
		for _, u := range s.used {
			if subtle.ConstantTimeCompare(u.Secret, secret) == 1 && !u.expired(now) && bytes.Equal(u.Pub, pub) {
				again = true
			}
		}
		return again, nil
	}
	inv := s.invites[match]
	s.invites = slices.Delete(s.invites, match, match+1)
	s.used = append(s.used, usedInvite{Secret: slices.Clone(inv.Secret), Pub: slices.Clone(pub), Exp: inv.Exp})
	if err := s.saveUsedLocked(ctx, now); err != nil {
		return false, err
	}
	return true, s.saveInvitesLocked(ctx, now)
}

// saveUsedLocked keeps the redeemed invites that have not expired. s.mu must be held.
func (s *Store) saveUsedLocked(ctx context.Context, now time.Time) error {
	s.used = slices.DeleteFunc(s.used, func(u usedInvite) bool { return u.expired(now) })
	return s.saveKVLocked(ctx, "used_invites", s.used)
}

// OnionKey is the key of this node's onion service ("ED25519-V3:..."), sealed like everything here, so its onion
// address stays the same across restarts; "" before the first.
func (s *Store) OnionKey(ctx context.Context) string {
	var v struct{ Key string }
	if err := s.loadKV(ctx, "onion", &v); err != nil {
		return ""
	}
	return v.Key
}

// SetOnionKey keeps the onion service's key.
func (s *Store) SetOnionKey(ctx context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveKVLocked(ctx, "onion", struct{ Key string }{key})
}
