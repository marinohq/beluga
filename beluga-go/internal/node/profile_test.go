package node

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/store"
)

// waitContact waits until n's contact for of satisfies ok.
func waitContact(t *testing.T, n, of *Node, what string, ok func(c map[string]any) bool) map[string]any {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if c, found := n.store.Get(of.id.PublicKey()); found {
			if v := c.Public(); ok(v) {
				return v
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	c, _ := n.store.Get(of.id.PublicKey())
	t.Fatalf("%s: contact is %+v", what, c.Public())
	return nil
}

// A contact sees a new name, a chosen Balu and a picture; a name the user gave the contact stays (spec §5.5).
func TestProfileReachesContacts(t *testing.T) {
	t.Parallel()
	a, b := newNode(t), newNode(t)
	befriend(t, a, b) // b names a "alice" itself; a takes b's suggestion
	events, cancel := a.Subscribe()
	defer cancel()

	if _, err := b.SetName("Bob"); err != nil {
		t.Fatal(err)
	}
	waitContact(t, a, b, "name", func(c map[string]any) bool { return c["name"] == "Bob" })
	waitEvent(t, events, "contact.updated")

	if err := b.SetPortrait("wave-3"); err != nil {
		t.Fatal(err)
	}
	waitContact(t, a, b, "portrait", func(c map[string]any) bool { return c["portrait"] == "wave-3" })

	img := image.NewNRGBA(image.Rect(0, 0, 300, 200))
	for i := range img.Pix {
		img.Pix[i] = 0xc0
	}
	img.Set(5, 5, color.Black)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "me.png")
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := b.SetPictureFile(path); err != nil {
		t.Fatal(err)
	}
	c := waitContact(t, a, b, "picture", func(c map[string]any) bool { return c["picture"] != "" })
	if c["portrait"] != "" {
		t.Fatalf("portrait %q kept beside the picture", c["portrait"])
	}
	got, err := a.Picture(c["picture"].(string))
	if err != nil {
		t.Fatal(err)
	}
	mine, err := b.Picture(c["picture"].(string))
	if err != nil || !bytes.Equal(got, mine) {
		t.Fatalf("picture differs: %v", err)
	}

	// b named a "alice": a's new name doesn't replace it, but a's Balu arrives.
	if _, err := a.SetName("Alice Liddell"); err != nil {
		t.Fatal(err)
	}
	if err := a.SetPortrait("tail-1"); err != nil {
		t.Fatal(err)
	}
	c = waitContact(t, b, a, "portrait from a", func(c map[string]any) bool { return c["portrait"] == "tail-1" })
	if c["name"] != "alice" {
		t.Fatalf("user's name for the contact replaced: %q", c["name"])
	}

	// Removing the picture removes it on the other side, and its row goes from both stores.
	if err := b.SetPortrait(""); err != nil {
		t.Fatal(err)
	}
	waitContact(t, a, b, "no picture", func(c map[string]any) bool { return c["picture"] == "" && c["portrait"] == "" })
	if _, err := a.Picture(got2hash(got)); err == nil {
		t.Fatal("a kept the contact's old picture")
	}
	if _, err := b.Picture(got2hash(got)); err == nil {
		t.Fatal("b kept its old picture")
	}
}

func got2hash(data []byte) string { return store.PictureHash(data) }

// An older profile never replaces a newer one, and a bad portrait is refused.
func TestProfileRules(t *testing.T) {
	t.Parallel()
	a := newNode(t)
	if err := a.SetPortrait("Wave-3"); err == nil {
		t.Fatal("bad portrait accepted")
	}
	if err := a.SetPictureFile(filepath.Join(t.TempDir(), "missing.png")); err == nil {
		t.Fatal("missing file accepted")
	}
	bad := filepath.Join(t.TempDir(), "x.svg")
	if err := os.WriteFile(bad, []byte("<svg/>"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := a.SetPictureFile(bad); err == nil {
		t.Fatal("svg accepted as a picture")
	}
	v := a.store.Profile().Version
	if _, err := a.SetName("Same"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SetName("Same"); err != nil {
		t.Fatal(err)
	}
	if got := a.store.Profile().Version; got != v+1 {
		t.Fatalf("version %d after one change from %d", got, v)
	}
}
