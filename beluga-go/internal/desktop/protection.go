package desktop

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"

	"github.com/marinohq/beluga/beluga-go/internal/api"
	"github.com/marinohq/beluga/beluga-go/internal/client"
)

// How this computer keeps the user's data (ADR 0017): the Protection card of Settings.

// KeyMissing is Info.Protection when the node can't open its data (client.ErrKey): the app runs without it, to say so.
const KeyMissing = "key_missing"

// ProtectResult answers "Protect this computer".
type ProtectResult struct {
	OK              bool   `json:"ok"`
	Protection      string `json:"protection,omitempty"`
	NeedsPassphrase bool   `json:"needs_passphrase,omitempty"` // no keyring here: ask for a passphrase
	Message         string `json:"message,omitempty"`
	Unchanged       bool   `json:"unchanged,omitempty"` // the node itself answered that nothing changed
}

// UnlockResult answers starting the node with a passphrase. Locked: that passphrase doesn't open the data, which the
// page tells apart from other failures by this flag, never by the words of Message.
type UnlockResult struct {
	OK      bool   `json:"ok"`
	Locked  bool   `json:"locked,omitempty"`
	Message string `json:"message,omitempty"`
}

// Unlocked turns the outcome of starting with a passphrase into an UnlockResult.
func Unlocked(err error) UnlockResult {
	switch {
	case err == nil:
		return UnlockResult{OK: true}
	case errors.Is(err, client.ErrKey):
		return UnlockResult{Locked: true, Message: "That passphrase doesn't open your data."}
	default:
		return UnlockResult{Message: client.Clean(err.Error(), false)}
	}
}

// Protect encrypts the node's data with a key in the keyring, or with passphrase if it isn't "".
func (s *Service) Protect(passphrase string) ProtectResult {
	params := map[string]any{}
	if passphrase != "" {
		params["passphrase"] = passphrase
	}
	var r struct {
		Protection string `json:"protection"`
	}
	err := client.LongCall(s.API, "identity.protect", params, &r)
	if err == nil {
		return ProtectResult{OK: true, Protection: r.Protection}
	}
	rpc, ok := errors.AsType[*api.Error](err)
	switch {
	case !ok:
		return ProtectResult{Message: "The answer got lost. Open Settings again to see whether this computer is protected."}
	case rpc.Code == api.CodeNoKeyring:
		return ProtectResult{NeedsPassphrase: true, Unchanged: true, Message: client.Clean(rpc.Message, false)}
	case rpc.Code == api.CodeMethodNotFound: // a Python node
		return ProtectResult{Unchanged: true, Message: "This node can't be protected from here."}
	}
	return ProtectResult{Unchanged: true, Message: client.Clean(rpc.Message, false)}
}

// Recovery is a saved recovery file: the code that opens it is shown once and kept nowhere.
type Recovery struct {
	Code string `json:"code"`
}

// SaveRecovery exports a backup to path, which the user chose in the system's dialog (it asked before replacing a
// file). An existing file is replaced only by a complete one.
func (s *Service) SaveRecovery(path string) (Recovery, error) {
	if !filepath.IsAbs(path) {
		return Recovery{}, errors.New("choose a folder to save in")
	}
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return Recovery{}, err
	}
	tmp := filepath.Join(filepath.Dir(path), ".beluga-recovery-"+hex.EncodeToString(b[:]))
	var r struct {
		Code string `json:"recovery_code"`
	}
	if err := client.LongCall(s.API, "backup.export", map[string]any{"path": tmp}, &r); err != nil {
		_ = os.Remove(tmp)
		return Recovery{}, err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return Recovery{}, errors.New("the recovery file could not be saved there")
	}
	return Recovery{Code: r.Code}, nil
}
