package invite

import (
	"encoding/base32"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/cborx"
)

// Invite format constants (spec/app-protocol.md §4).
const (
	Scheme = "beluga://invite/"
	// WebPrefix starts the web form: a page for people without Beluga. The invite is the part after "#", which a
	// browser never sends to the server.
	WebPrefix = "https://marinohq.github.io/beluga/invite/#"
	Version   = 1
	PubLen    = 32
	SecretLen = 16
)

// ErrInvalid reports a malformed or unsupported invite.
var ErrInvalid = errors.New("invite: invalid")

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// Invite is an out-of-band contact invitation.
type Invite struct {
	Pub    []byte
	Hints  []string
	Secret []byte
	Exp    uint64
}

type wireInvite struct {
	Version uint64   `cbor:"0,keyasint"`
	Pub     []byte   `cbor:"1,keyasint"`
	Hints   []string `cbor:"2,keyasint"`
	Secret  []byte   `cbor:"3,keyasint"`
	Exp     uint64   `cbor:"4,keyasint"`
}

func (i *Invite) validate() error {
	if len(i.Pub) != PubLen {
		return fmt.Errorf("%w: pub must be %d bytes", ErrInvalid, PubLen)
	}
	if len(i.Secret) != SecretLen {
		return fmt.Errorf("%w: secret must be %d bytes", ErrInvalid, SecretLen)
	}
	return nil
}

// String omits the secret so invites are safe to log.
func (i *Invite) String() string {
	return fmt.Sprintf("Invite(pub=%x…, hints=%d, exp=%d)", i.Pub[:min(4, len(i.Pub))], len(i.Hints), i.Exp)
}

// Expired reports whether the invite has expired at time now.
func (i *Invite) Expired(now time.Time) bool { return now.Unix() >= int64(i.Exp) } //nolint:gosec // exp fits in int64 for any real date

// URI encodes the invite as beluga://invite/<lowercase base32>.
func (i *Invite) URI() (string, error) {
	if err := i.validate(); err != nil {
		return "", err
	}
	hints := i.Hints
	if hints == nil {
		hints = []string{} // encode as an empty array, never null
	}
	raw, err := cborx.Marshal(wireInvite{Version: Version, Pub: i.Pub, Hints: hints, Secret: i.Secret, Exp: i.Exp})
	if err != nil {
		return "", err
	}
	return Scheme + strings.ToLower(b32.EncodeToString(raw)), nil
}

// WebLink turns a URI of ours into the web form of the same invite.
func WebLink(uri string) string { return WebPrefix + strings.TrimPrefix(uri, Scheme) }

// Parse decodes an invite, as a URI or a web link (upper- or lowercase base32).
func Parse(uri string) (*Invite, error) {
	rest, ok := strings.CutPrefix(uri, Scheme)
	if !ok {
		rest, ok = strings.CutPrefix(uri, WebPrefix)
	}
	if !ok {
		return nil, fmt.Errorf("%w: not a beluga invite", ErrInvalid)
	}
	raw, err := b32.DecodeString(strings.ToUpper(rest))
	if err != nil {
		return nil, fmt.Errorf("%w: base32: %w", ErrInvalid, err)
	}
	var w wireInvite
	if err := cborx.Unmarshal(raw, &w); err != nil {
		return nil, fmt.Errorf("%w: cbor: %w", ErrInvalid, err)
	}
	if w.Version != Version {
		return nil, fmt.Errorf("%w: unsupported version %d", ErrInvalid, w.Version)
	}
	inv := &Invite{Pub: w.Pub, Hints: w.Hints, Secret: w.Secret, Exp: w.Exp}
	if err := inv.validate(); err != nil {
		return nil, err
	}
	return inv, nil
}
