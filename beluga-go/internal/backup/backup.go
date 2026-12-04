// Package backup writes and reads a node's encrypted backup: its identity, profile name, contacts and message
// history, sealed under a generated recovery code. Local state, not wire format; Go node only.
//
// File: CBOR {0: 101, 1: kdf, 2: nonce, 3: ciphertext}, the identity file version 2 construction
// (spec/app-protocol.md §1.1) under version 101, so a backup never opens as an identity file. The plaintext is
// CBOR Contents. The passphrase is the 20 bytes behind the recovery code.
package backup

import (
	"crypto/rand"
	"encoding/base32"
	"errors"
	"fmt"
	"strings"

	"github.com/marinohq/beluga/beluga-go/internal/cborx"
	"github.com/marinohq/beluga/beluga-go/internal/identity"
)

// Version is the backup file's version field.
const Version = 101

// codeLen is the recovery code's entropy in bytes (160 bits), shown as 32 base32 characters.
const codeLen = 20

// ErrCode means the recovery code is wrong, or the file was changed.
var ErrCode = errors.New("backup: wrong recovery code, or the backup file was changed")

// Contact is one contact as stored in a backup.
type Contact struct {
	Pub      []byte   `cbor:"0,keyasint"`
	Name     string   `cbor:"1,keyasint"`
	Hints    []string `cbor:"2,keyasint"`
	AddedAt  int64    `cbor:"3,keyasint"`
	Verified bool     `cbor:"4,keyasint"`
	Lamport  uint64   `cbor:"5,keyasint,omitempty"` // the conversation's counter (chat 0.3.0)
}

// Message is one chat message as stored in a backup.
type Message struct {
	ID       []byte `cbor:"0,keyasint"`
	Contact  []byte `cbor:"1,keyasint"`
	Outgoing bool   `cbor:"2,keyasint"`
	Text     string `cbor:"3,keyasint"`
	SentAtMS uint64 `cbor:"4,keyasint"`
	State    string `cbor:"5,keyasint"`
	File     *File  `cbor:"6,keyasint,omitempty"` // a file item (spec/local-api.md); the file itself is not in the backup
	// The conversation log (chat 0.3.0); absent for messages without them, so older backups read the same.
	ReplyTo []byte    `cbor:"7,keyasint,omitempty"`
	Lamport uint64    `cbor:"8,keyasint,omitempty"`
	Sticker *Sticker  `cbor:"9,keyasint,omitempty"`
	Edited  bool      `cbor:"10,keyasint,omitempty"`
	Deleted bool      `cbor:"11,keyasint,omitempty"`
	Mine    *Reaction `cbor:"12,keyasint,omitempty"`
	Theirs  *Reaction `cbor:"13,keyasint,omitempty"`
	EditL   uint64    `cbor:"14,keyasint,omitempty"`
}

// Sticker is a sticker message's pack and index.
type Sticker struct {
	Pack  uint64 `cbor:"0,keyasint"`
	Index uint64 `cbor:"1,keyasint"`
}

// Reaction is one person's reaction and its Lamport value.
type Reaction struct {
	Emoji string `cbor:"0,keyasint"`
	L     uint64 `cbor:"1,keyasint"`
}

// File is a file item's attachment as stored in a backup: its name and size, and where it was on the machine that
// made the backup (it may not exist where the backup is restored).
type File struct {
	Name string `cbor:"0,keyasint"`
	Size uint64 `cbor:"1,keyasint"`
	Path string `cbor:"2,keyasint,omitempty"`
}

// Contents is everything a backup restores.
type Contents struct {
	Seed     []byte    `cbor:"0,keyasint"`
	Profile  string    `cbor:"1,keyasint"`
	Contacts []Contact `cbor:"2,keyasint"`
	Messages []Message `cbor:"3,keyasint"`
}

var enc = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewCode returns a fresh recovery code, as eight groups of four characters ("ABCD-EFGH-…").
func NewCode() (string, error) {
	b := make([]byte, codeLen)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("backup: random code: %w", err)
	}
	s := enc.EncodeToString(b)
	groups := make([]string, 0, len(s)/4)
	for i := 0; i < len(s); i += 4 {
		groups = append(groups, s[i:i+4])
	}
	return strings.Join(groups, "-"), nil
}

// parseCode accepts a code in any case, with or without dashes and spaces.
func parseCode(code string) ([]byte, error) {
	clean := strings.Map(func(r rune) rune {
		if r == '-' || r == ' ' {
			return -1
		}
		return r
	}, strings.ToUpper(strings.TrimSpace(code)))
	b, err := enc.DecodeString(clean)
	if err != nil || len(b) != codeLen {
		return nil, errors.New("backup: that is not a recovery code (32 letters and digits, in groups of four)")
	}
	return b, nil
}

// Seal encrypts c under code.
func Seal(c Contents, code string, p identity.KDFParams) ([]byte, error) {
	key, err := parseCode(code)
	if err != nil {
		return nil, err
	}
	plain, err := cborx.Marshal(c)
	if err != nil {
		return nil, err
	}
	return identity.SealBlob(Version, key, plain, p)
}

// Open decrypts a backup file with its recovery code.
func Open(data []byte, code string) (Contents, error) {
	key, err := parseCode(code)
	if err != nil {
		return Contents{}, err
	}
	plain, err := identity.OpenBlob(Version, data, key)
	if errors.Is(err, identity.ErrSealed) {
		return Contents{}, ErrCode
	}
	if err != nil {
		return Contents{}, fmt.Errorf("backup: not a Beluga backup: %w", err)
	}
	var c Contents
	if err := cborx.Unmarshal(plain, &c); err != nil {
		return Contents{}, fmt.Errorf("backup: %w", err)
	}
	if len(c.Seed) != 32 {
		return Contents{}, errors.New("backup: no identity in the file")
	}
	return c, nil
}
