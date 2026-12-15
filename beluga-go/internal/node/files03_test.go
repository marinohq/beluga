package node

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/store"
)

// A voice message goes over filex 0.3.0 with its kind and length, which the receiver's item shows (spec §5.7).
func TestVoiceMessageKind(t *testing.T) {
	t.Parallel()
	a, b := newNode(t), newNode(t)
	befriend(t, a, b)
	src := filepath.Join(t.TempDir(), "voice.ogg")
	if err := os.WriteFile(src, []byte("OggS not really opus"), 0o600); err != nil {
		t.Fatal(err)
	}
	in, cancelIn := a.Subscribe()
	defer cancelIn()
	if _, err := b.SendFileAs(context.Background(), "alice", src, "voice", 4200); err != nil {
		t.Fatal(err)
	}
	ev := waitEvent(t, in, "chat.message")
	file, _ := ev["message"].(map[string]any)["file"].(map[string]any)
	if file["kind"] != "voice" || file["duration_ms"] != uint64(4200) || file["mime"] != "audio/ogg" {
		t.Fatalf("incoming voice item %v", file)
	}
	sent, err := b.History("alice")
	if err != nil || len(sent) != 1 || sent[0].File.Kind != "voice" || sent[0].File.DurationMS != 4200 {
		t.Fatalf("sender item %+v %v", sent, err)
	}
}

// Without a kind, a file is what its name says it is.
func TestKindFromName(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{"Holiday.JPG": "image", "clip.mp4": "video", "song.mp3": "file", "notes": "file"} {
		if got := kindOf(&store.File{Name: name}); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
	if got := kindOf(&store.File{Name: "a.ogg", Kind: "voice"}); got != "voice" {
		t.Errorf("a voice message is %s", got)
	}
	if _, err := newNode(t).SendFileAs(context.Background(), "nobody", "/x", "song", 0); err == nil {
		t.Error("an unknown kind was taken")
	}
}

// At a start, the partial files that a resume may finish stay; left-over parts and partial files too old to resume
// go. Removing the contact removes its partial files.
func TestPartialFilesAtStartAndRemove(t *testing.T) {
	t.Parallel()
	a, b := newNode(t), newNode(t)
	befriend(t, a, b)
	dl := a.cfg.Downloads
	if err := os.MkdirAll(dl, 0o700); err != nil {
		t.Fatal(err)
	}
	part := func(name string) string {
		p := filepath.Join(dl, name)
		if err := os.WriteFile(p, []byte("half"), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	fresh, old, stray := part(".00000000000000aa.part"), part(".00000000000000bb.part"), part(".00000000000000cc.part")
	pub := b.id.PublicKey()
	ctx := context.Background()
	now := time.Now()
	put := func(id byte, path string, at time.Time) {
		if err := a.store.PutPartial(ctx, pub, bytes.Repeat([]byte{id}, 16), store.Partial{
			Path: path, Chunks: 1, Size: 9, ChunkSize: 4, BLAKE3: make([]byte, 32), AtMS: at.UnixMilli(),
		}); err != nil {
			t.Fatal(err)
		}
	}
	put(1, fresh, now)
	put(2, old, now.Add(-store.PartialFor-time.Minute))

	sweepParts(dl, true, a.sweepPartials())
	if _, err := os.Stat(fresh); err != nil {
		t.Fatalf("a partial file that can resume was swept: %v", err)
	}
	for _, p := range []string{old, stray} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("%s is still there", filepath.Base(p))
		}
	}
	if _, ok, _ := a.store.GetPartial(ctx, pub, bytes.Repeat([]byte{2}, 16), now); ok {
		t.Fatal("the expired partial file is still recorded")
	}

	if _, err := a.RemoveContact(ctx, identityShort(b)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(fresh); !os.IsNotExist(err) {
		t.Fatal("the removed contact's partial file is still there")
	}
}
