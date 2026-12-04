package node

import (
	"context"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBackupExportRestore(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, b := newNode(t), newNode(t)
	befriend(t, a, b)
	if _, err := b.SetName("Bob"); err != nil {
		t.Fatal(err)
	}
	first, err := b.SendChat(ctx, "alice", "before the backup")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Edit(ctx, "alice", hex.EncodeToString(first.ID), "before the backup, edited"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.React(ctx, "alice", hex.EncodeToString(first.ID), "🐋"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Verify(ctx, "alice", true); err != nil {
		t.Fatal(err)
	}
	pic := filepath.Join(t.TempDir(), "pic.png")
	if err := os.WriteFile(pic, []byte("png"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := b.SendFile(ctx, "alice", pic); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "bob.beluga-backup")
	r, err := b.ExportBackup(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if r["contacts"] != 1 || r["messages"] != 2 {
		t.Fatalf("export: %v", r)
	}
	if _, err := b.ExportBackup(ctx, path); err == nil || !strings.Contains(err.Error(), "exists") {
		t.Fatalf("overwrote an existing file: %v", err)
	}
	code := r["recovery_code"].(string)
	data := readFile(t, path)

	dir := t.TempDir()
	if _, _, err := Restore(ctx, dir, nil, data, "AAAA-AAAA-AAAA-AAAA-AAAA-AAAA-AAAA-AAAA"); err == nil {
		t.Fatal("restored with a wrong code")
	}
	if nc, nm, err := Restore(ctx, dir, []byte("new passphrase"), data, code); err != nil || nc != 1 || nm != 2 {
		t.Fatalf("restore: %d %d %v", nc, nm, err)
	}
	if _, _, err := Restore(ctx, dir, nil, data, code); err == nil {
		t.Fatal("restored over an existing identity")
	}
	if _, err := New(Config{DataDir: dir, Listen: loopback}); err == nil {
		t.Fatal("restored identity opened without its new passphrase")
	}
	_ = b.Close() // one identity, one running node
	nb, err := New(Config{DataDir: dir, Listen: loopback, Passphrase: []byte("new passphrase")})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = nb.Close() }()
	if !nb.id.PublicKey().Equal(b.id.PublicKey()) || nb.store.ProfileName() != "Bob" {
		t.Fatal("identity or profile not restored")
	}
	c, err := nb.find("alice")
	if err != nil || !c.Verified {
		t.Fatalf("contact: %+v %v", c, err)
	}
	hist, err := nb.History("alice")
	if err != nil || len(hist) != 2 || hist[0].Text != "before the backup, edited" || !hist[0].Edited ||
		hist[0].Mine == nil || hist[0].Mine.Emoji != "🐋" || hist[0].Lamport != 1 {
		t.Fatalf("history: %+v %v", hist, err)
	}
	if c.Lamport < 3 { // the message, the edit and the reaction
		t.Fatalf("the conversation's counter went back to %d", c.Lamport)
	}
	if f := hist[1].File; f == nil || f.Name != "pic.png" || f.Path != pic || hist[1].State != "delivered" {
		t.Fatalf("the file item lost its attachment in the backup: %+v", hist[1])
	}
	// The restored node still reaches alice, who knows it by the same key.
	if m, err := nb.SendChat(ctx, "alice", "after the restore"); err != nil || m.State != "delivered" {
		t.Fatalf("send after restore: %+v %v", m, err)
	}
}
