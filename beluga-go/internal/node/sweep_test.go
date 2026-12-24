package node

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/store"
)

// Partial files and what is remembered about received files go when they are too old, also from a node that isn't
// started again for weeks.
func TestSweepWhileRunning(t *testing.T) {
	t.Parallel()
	a, err := New(Config{DataDir: t.TempDir(), Listen: loopback, sweepEvery: 20 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	ctx, pub := context.Background(), bytes.Repeat([]byte{1}, 32)
	must(t, a.store.Put(ctx, store.Contact{Pub: pub, Name: "bob"}))
	must(t, os.MkdirAll(a.cfg.Downloads, 0o700))
	part := func(id byte, age time.Duration) string {
		p := writeFile(t, filepath.Join(a.cfg.Downloads, "."+string(rune('a'+id))+"123456789abcdef.part"), "half")
		must(t, a.store.PutPartial(ctx, pub, bytes.Repeat([]byte{id}, 16), store.Partial{
			Path: p, Chunks: 1, Size: 9, ChunkSize: 4, BLAKE3: make([]byte, 32), AtMS: time.Now().Add(-age).UnixMilli(),
		}))
		return p
	}
	fresh, old := part(1, time.Hour), part(2, store.PartialFor+time.Minute)
	for deadline := time.Now().Add(patience); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(old); errors.Is(err, os.ErrNotExist) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("a partial file that is too old is still there")
		}
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatal(err)
	}
}
