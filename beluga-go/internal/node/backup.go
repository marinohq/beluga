package node

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/backup"
	"github.com/marinohq/beluga/beluga-go/internal/identity"
	"github.com/marinohq/beluga/beluga-go/internal/store"
)

// ExportBackup writes an encrypted backup of the identity, profile, contacts and message history to path, which
// must not exist yet, and returns the recovery code that opens it. The code is shown once and never stored.
func (n *Node) ExportBackup(ctx context.Context, path string) (map[string]any, error) {
	if path == "" || !filepath.IsAbs(path) {
		return nil, userErr("backup path must be absolute")
	}
	c := backup.Contents{Seed: n.id.Seed(), Profile: n.store.ProfileName()}
	for _, k := range n.store.Contacts() {
		c.Contacts = append(c.Contacts, backup.Contact{
			Pub: k.Pub, Name: k.Name, Hints: k.Hints, AddedAt: k.AddedAt, Verified: k.Verified, Lamport: k.Lamport,
		})
		ms, err := n.store.History(ctx, k.Pub, math.MaxInt32)
		if err != nil {
			return nil, err
		}
		for _, m := range ms {
			bm := backup.Message{
				ID: m.ID, Contact: m.Contact, Outgoing: m.Outgoing, Text: m.Text, SentAtMS: m.SentAtMS, State: m.State,
				ReplyTo: m.ReplyTo, Lamport: m.Lamport, Edited: m.Edited, EditL: m.EditL, Deleted: m.Deleted,
			}
			if st := m.Sticker; st != nil {
				bm.Sticker = &backup.Sticker{Pack: st.Pack, Index: st.Index}
			}
			if r := m.Mine; r != nil {
				bm.Mine = &backup.Reaction{Emoji: r.Emoji, L: r.L}
			}
			if r := m.Theirs; r != nil {
				bm.Theirs = &backup.Reaction{Emoji: r.Emoji, L: r.L}
			}
			if f := m.File; f != nil {
				bm.File = &backup.File{Name: f.Name, Size: f.Size, Path: f.Path}
			}
			c.Messages = append(c.Messages, bm)
		}
	}
	code, err := backup.NewCode()
	if err != nil {
		return nil, err
	}
	data, err := backup.Seal(c, code, identity.DefaultKDF)
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // the user chose the path
	if errors.Is(err, os.ErrExist) {
		return nil, userErr("that file already exists; pick a new name")
	}
	if err != nil {
		return nil, userErr("can't write the backup there")
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return nil, userErr("can't write the backup there")
	}
	if err := f.Close(); err != nil {
		return nil, userErr("can't write the backup there")
	}
	if err := n.store.SetBackupAt(ctx, time.Now()); err != nil {
		slog.Warn("could not record that a backup was made", "err", err)
	}
	return map[string]any{
		"path": path, "recovery_code": code, "contacts": len(c.Contacts), "messages": len(c.Messages),
	}, nil
}

// Restore fills an empty data directory from a backup, before a node starts there. The identity file is
// encrypted with passphrase when one is given, as on first start. It refuses a directory that has an identity.
func Restore(ctx context.Context, dir string, passphrase, data []byte, code string) (contacts, messages int, err error) {
	c, err := backup.Open(data, code)
	if err != nil {
		return 0, 0, err
	}
	for _, name := range []string{"identity.cbor", "beluga.db"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return 0, 0, fmt.Errorf("restore: %s already has a Beluga identity; restore into a new data directory", dir)
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return 0, 0, fmt.Errorf("restore: data dir: %w", err)
	}
	id, err := identity.FromSeed(c.Seed)
	if err != nil {
		return 0, 0, err
	}
	defer func() { // a failed restore leaves nothing behind, so it can be retried
		if err != nil {
			for _, name := range []string{"identity.cbor", "beluga.db", "beluga.db-wal", "beluga.db-shm"} {
				_ = os.Remove(filepath.Join(dir, name))
			}
		}
	}()
	path := filepath.Join(dir, "identity.cbor")
	if len(passphrase) == 0 {
		err = id.Save(path)
	} else {
		err = id.SaveEncrypted(path, passphrase, identity.DefaultKDF)
	}
	if err != nil {
		return 0, 0, err
	}
	key, err := id.StoreKey()
	if err != nil {
		return 0, 0, err
	}
	st, err := store.Open(ctx, dir, key)
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = st.Close() }()
	if err := st.SetProfileName(ctx, c.Profile); err != nil {
		return 0, 0, err
	}
	for _, k := range c.Contacts {
		if err := st.Put(ctx, store.Contact{Pub: k.Pub, Name: k.Name, Hints: k.Hints, AddedAt: k.AddedAt, Verified: k.Verified}); err != nil {
			return 0, 0, err
		}
		if err := st.Observe(ctx, k.Pub, k.Lamport); err != nil {
			return 0, 0, err
		}
	}
	for _, m := range c.Messages {
		sm := store.Message{
			ID: m.ID, Contact: m.Contact, Outgoing: m.Outgoing, Text: m.Text, SentAtMS: m.SentAtMS, State: m.State,
			ReplyTo: m.ReplyTo, Lamport: m.Lamport, Edited: m.Edited, EditL: m.EditL, Deleted: m.Deleted,
		}
		if st := m.Sticker; st != nil {
			sm.Sticker = &store.Sticker{Pack: st.Pack, Index: st.Index}
		}
		if r := m.Mine; r != nil {
			sm.Mine = &store.Reaction{Emoji: r.Emoji, L: r.L}
		}
		if r := m.Theirs; r != nil {
			sm.Theirs = &store.Reaction{Emoji: r.Emoji, L: r.L}
		}
		if f := m.File; f != nil {
			sm.File = &store.File{Name: f.Name, Size: f.Size, Path: f.Path}
			if sm.State == store.StateSending {
				sm.State = store.StateWaiting // a transfer doesn't survive a backup either
			}
		}
		if _, err := st.AddMessage(ctx, sm); err != nil {
			return 0, 0, err
		}
	}
	for _, k := range c.Contacts { // read on the old device
		if _, err := st.MarkRead(ctx, k.Pub, nil); err != nil {
			return 0, 0, err
		}
	}
	return len(c.Contacts), len(c.Messages), nil
}
