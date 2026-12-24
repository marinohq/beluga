package node

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"github.com/marinohq/beluga/beluga-go/internal/identity"
)

// A photo sent with clean arrives without its location, under its own name; the copy goes with the contact, and a
// damaged photo isn't sent at all.
func TestSendFileClean(t *testing.T) {
	t.Parallel()
	a, b := newNode(t), newNode(t)
	befriend(t, a, b)
	ctx, home := context.Background(), t.TempDir()
	var enc bytes.Buffer
	if err := jpeg.Encode(&enc, image.NewGray(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	gps := []byte("\xFF\xE1\x00\x1BExif\x00\x00GPS 52.5200 N 13.40")
	photo := append(append(append([]byte{}, enc.Bytes()[:2]...), gps...), enc.Bytes()[2:]...)
	src := filepath.Join(home, "beach.jpg")
	if err := os.WriteFile(src, photo, 0o600); err != nil {
		t.Fatal(err)
	}
	in, cancel := a.Subscribe()
	defer cancel()
	res, err := b.SendFileClean(ctx, "alice", src, "", 0)
	if err != nil || res["name"] != "beach.jpg" {
		t.Fatalf("%v, %v", res, err)
	}
	waitEvent(t, in, "chat.message")
	got, err := a.History(identity.Short(b.id.NodeID()))
	if err != nil || len(got) != 1 {
		t.Fatalf("arrived: %+v, %v", got, err)
	}
	if data, err := os.ReadFile(got[0].File.Path); err != nil || bytes.Contains(data, []byte("52.52")) {
		t.Fatalf("the location arrived too (%v)", err)
	}
	if data, _ := os.ReadFile(src); !bytes.Equal(data, photo) { //nolint:gosec // the test's own file
		t.Fatal("the original changed")
	}

	broken := filepath.Join(home, "broken.jpg")
	if err := os.WriteFile(broken, []byte("\xFF\xD8\xFF\xE1\x00\x40Exif"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := b.SendFileClean(ctx, "alice", broken, "", 0); err == nil {
		t.Fatal("a damaged photo went out")
	}
	if sent, _ := b.History("alice"); len(sent) != 1 {
		t.Fatalf("history %+v", sent)
	}

	copies := filepath.Join(b.cfg.DataDir, "sent")
	if left, _ := filepath.Glob(filepath.Join(copies, "*", "*", "*")); len(left) != 1 {
		t.Fatalf("copies %v", left)
	}
	if _, err := b.RemoveContact(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(copies); len(left) != 0 {
		t.Fatalf("copies kept after the contact was removed: %v", left)
	}
}
