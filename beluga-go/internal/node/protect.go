package node

import (
	"context"
	"log/slog"
	"path/filepath"

	"github.com/marinohq/beluga/beluga-go/internal/identity"
	"github.com/marinohq/beluga/beluga-go/internal/keyring"
)

// minPassphrase is the shortest passphrase Protect takes. Argon2id slows guessing down; it can't make up for a few
// letters.
const minPassphrase = 8

// Protect encrypts the identity (and with it the store, which is keyed from it) of a node that isn't protected yet:
// with a new random key in the keyring, or with the user's passphrase. The clear identity file is replaced only after
// the encrypted one was written and opened again (identity.SaveEncrypted).
func (n *Node) Protect(ctx context.Context, passphrase string) (map[string]any, error) {
	n.protecting.Lock() // one at a time; protectMu isn't held while the keyring is slow, so node.info answers
	defer n.protecting.Unlock()
	if n.Protection() != keyring.None {
		return nil, userErr("this node is already protected")
	}
	source, key := keyring.FromPassphrase, []byte(passphrase)
	if passphrase == "" {
		var err error
		if key, err = keyring.NewKey(ctx, n.cfg.Keyring, n.cfg.DataDir); err != nil {
			slog.Debug("protect: no key", "err", err)
			return nil, ErrNoKeyring
		}
		source = keyring.FromKeyring
	} else if len(passphrase) < minPassphrase {
		return nil, userErr("passphrase: at least 8 characters")
	}
	if err := n.id.SaveEncrypted(filepath.Join(n.cfg.DataDir, "identity.cbor"), key, identity.DefaultKDF); err != nil {
		if source == keyring.FromKeyring {
			keyring.Drop(ctx, n.cfg.Keyring, n.cfg.DataDir) // nothing is encrypted with it
		}
		slog.Warn("protect: the identity file was not changed", "err", err)
		return nil, userErr("the encrypted identity could not be written; nothing was changed")
	}
	n.protectMu.Lock()
	n.protection = source
	n.protectMu.Unlock()
	if source == keyring.FromPassphrase {
		keyring.Drop(ctx, n.cfg.Keyring, n.cfg.DataDir) // a key from an earlier try, if there is one: nothing needs it now
	}
	slog.Info("identity and history are encrypted at rest now", "with", string(source))
	return map[string]any{"protection": string(source)}, nil
}
