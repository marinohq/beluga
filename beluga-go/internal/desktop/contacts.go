package desktop

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"rsc.io/qr"

	"github.com/marinohq/beluga/beluga-go/internal/api"
	"github.com/marinohq/beluga/beluga-go/internal/client"
	"github.com/marinohq/beluga/beluga-go/internal/discovery/invite"
)

// G2: first contact without a terminal (invite, add, verify, remove). Plan §7.

// inviteTTL is how long an invite from the app stays valid. One day, like the CLI default: long enough to send it
// by mail, short enough that a forgotten link soon stops working.
const inviteTTL = 24 * time.Hour

// qrHints keeps the QR code small enough to scan from a screen: the node ranks addresses best first (local-api.md),
// and one or two good ones are enough in person. The link carries the same invite, so both stay one-time.
const qrHints = 4

// MaxInvite bounds what the Add dialog accepts before parsing (a real invite is a few hundred bytes).
const MaxInvite = 4096

// Invite is a fresh one-time invite: the link to send, its web form for a friend without Beluga, and the same invite as a
// QR code (a PNG data URL).
type Invite struct {
	URI       string `json:"uri"`
	Link      string `json:"link"`
	QR        string `json:"qr"`
	ExpiresAt int64  `json:"expires_at_ms"`
}

// Safety is what the verify screen shows: the 60-digit number in twelve groups of five.
type Safety struct {
	Short    string   `json:"short"`
	Name     string   `json:"name"`
	Groups   []string `json:"groups"`
	Verified bool     `json:"verified"`
	// QR shows the same 60 digits as a code (PNG data URL): a phone camera on the friend's screen reads them out,
	// one more way to compare. It holds nothing secret; the number is derived from both public keys.
	QR string `json:"qr"`
}

func (s *Service) CreateInvite() (Invite, error) {
	var r struct {
		URI string `json:"uri"`
	}
	if err := s.API.Call("invite.create", map[string]any{"ttl_s": int(inviteTTL.Seconds()), "max_hints": qrHints}, &r); err != nil {
		return Invite{}, err
	}
	png, err := qrPNG(r.URI)
	if err != nil {
		return Invite{}, err
	}
	exp := time.Now().Add(inviteTTL).UnixMilli()
	if inv, err := invite.Parse(r.URI); err == nil && inv.Exp > 0 {
		exp = int64(inv.Exp) * 1000 //nolint:gosec // seconds since 1970 fit
	}
	return Invite{URI: r.URI, Link: invite.WebLink(r.URI), QR: png, ExpiresAt: exp}, nil
}

// Added is what AddContact gives the window: the new contact, or Waiting when the inviter didn't answer and the node
// keeps trying by itself until the invite expires (local-api.md contact.add, code 4). The contact then arrives as a
// contact.added event.
type Added struct {
	Contact *client.Contact `json:"contact,omitempty"`
	Waiting bool            `json:"waiting"`
}

// AddContact redeems an invite link. It can take a while (the node dials the inviter), so it runs on its own
// connection. name is optional: empty keeps the name the inviter chose.
func (s *Service) AddContact(uri, name string) (Added, error) {
	uri = strings.TrimSpace(uri)
	name = strings.TrimSpace(name)
	switch {
	case uri == "":
		return Added{}, errors.New("paste the invite link your friend sent you")
	case len(uri) > MaxInvite:
		return Added{}, errors.New("that is too long to be a Beluga invite link")
	}
	if _, err := invite.Parse(uri); err != nil {
		return Added{}, errors.New("that doesn't look like a Beluga invite link (it starts with " + invite.Scheme + ")")
	}
	if err := checkName(name); err != nil {
		return Added{}, err
	}
	params := map[string]any{"uri": uri}
	if name != "" {
		params["name"] = name
	}
	var c client.Contact
	if err := client.LongCall(s.API, "contact.add", params, &c); err != nil {
		if e, ok := errors.AsType[*api.Error](err); ok && e.Code == api.CodeWaiting {
			return Added{Waiting: true}, nil
		}
		return Added{}, err
	}
	cleanContact(&c)
	return Added{Contact: &c}, nil
}

// Pending lists the invites the node keeps trying. A node without them (Python) has none.
func (s *Service) Pending() ([]client.Pending, error) {
	var r struct {
		Pending []client.Pending `json:"pending"`
	}
	if err := s.API.Call("contact.pending", nil, &r); err != nil {
		if e, ok := errors.AsType[*api.Error](err); ok && e.Code == api.CodeMethodNotFound {
			return []client.Pending{}, nil
		}
		return nil, err
	}
	return cleanPending(r.Pending), nil
}

// CancelPending stops trying the invite from the inviter with this short ID.
func (s *Service) CancelPending(short string) error {
	if !shortRe.MatchString(short) {
		return errors.New("not a contact ID")
	}
	return s.API.Call("contact.cancel", map[string]any{"contact": short}, nil)
}

// cleanPending keeps the entries with a valid short ID, their names cleaned like contacts'.
func cleanPending(ps []client.Pending) []client.Pending {
	out := make([]client.Pending, 0, len(ps))
	for _, p := range ps {
		if shortRe.MatchString(p.Short) {
			p.Name = cleanName(p.Name)
			out = append(out, p)
		}
	}
	return out
}

func (s *Service) Safety(short string) (Safety, error) {
	if !shortRe.MatchString(short) {
		return Safety{}, errors.New("not a contact ID")
	}
	var r struct {
		Name     string `json:"name"`
		Number   string `json:"safety_number"`
		Verified bool   `json:"verified"`
	}
	if err := s.API.Call("contact.safety", map[string]any{"contact": short}, &r); err != nil {
		return Safety{}, err
	}
	groups := strings.Fields(r.Number)
	if len(groups) != 12 {
		return Safety{}, errors.New("the node sent a safety number in an unexpected format")
	}
	png, err := qrPNG(strings.Join(groups, " "))
	if err != nil {
		return Safety{}, err
	}
	return Safety{Short: short, Name: client.Clean(r.Name, false), Groups: groups, Verified: r.Verified, QR: png}, nil
}

func (s *Service) SetVerified(short string, verified bool) (client.Contact, error) {
	if !shortRe.MatchString(short) {
		return client.Contact{}, errors.New("not a contact ID")
	}
	var c client.Contact
	if err := s.API.Call("contact.verify", map[string]any{"contact": short, "verified": verified}, &c); err != nil {
		return client.Contact{}, err
	}
	cleanContact(&c)
	return c, nil
}

// RemoveContact deletes the contact and the conversation; they can come back only with a new invite.
func (s *Service) RemoveContact(short string) error {
	if !shortRe.MatchString(short) {
		return errors.New("not a contact ID")
	}
	if err := s.API.Call("contact.remove", map[string]any{"contact": short}, nil); err != nil {
		return err
	}
	if s.SentDir != "" { // the copies of what was sent to them go with the conversation
		_ = os.RemoveAll(filepath.Join(s.SentDir, short))
	}
	return nil
}

// checkName applies the spec's name rule (app-protocol: 0–64 UTF-8 bytes, no control or bidi formatting characters)
// with messages for people; the node checks again.
func checkName(name string) error {
	switch {
	case !utf8.ValidString(name):
		return errors.New("the name is not valid text")
	case len(name) > 64:
		return errors.New("the name is too long (at most 64 bytes)")
	case client.Clean(name, false) != name:
		return errors.New("the name contains characters that can't be shown")
	}
	return nil
}

// qrPNG draws text as a QR code (dark on light, 8 px modules, quiet zone included) for an <img> data URL.
func qrPNG(text string) (string, error) {
	code, err := qr.Encode(text, qr.L)
	if err != nil {
		return "", err
	}
	code.Scale = 8
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(code.PNG()), nil
}
