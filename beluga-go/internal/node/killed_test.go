package node

import (
	"context"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/p2p"
	"github.com/marinohq/beluga/beluga-go/internal/store"
)

// copyData copies the files of n's data folder as they are on disk now.
func copyData(t *testing.T, n *Node) string {
	t.Helper()
	dir := t.TempDir()
	des, err := os.ReadDir(n.cfg.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range des {
		if d.Type().IsRegular() && d.Name() != "node.lock" {
			if err := os.WriteFile(filepath.Join(dir, d.Name()), readFile(t, filepath.Join(n.cfg.DataDir, d.Name())), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	return dir
}

// The receiver is killed after the file got its name and before it is recorded. The sender offers it again, and there is
// one file and one item, not a second copy.
func TestKilledBetweenSavingAndRecording(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		old   bool // over filex 0.2.0
		empty bool // killed a moment earlier: only the empty file that takes the name is there
	}{
		"saved, 0.3":    {false, false},
		"saved, 0.2":    {true, false},
		"only the name": {false, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var snapshot, saved, body string
			killed := make(chan struct{})
			var a *Node
			a, err := New(Config{DataDir: t.TempDir(), Listen: loopback, Downloads: t.TempDir(), saved: func(path string) error {
				select {
				case <-killed:
				default:
					snapshot, saved, body = copyData(t, a), path, string(readFile(t, path))
					close(killed)
				}
				return errors.New("killed")
			}})
			if err != nil {
				t.Fatal(err)
			}
			b := newNode(t)
			befriend(t, a, b)
			src := writeFile(t, filepath.Join(t.TempDir(), "notes.txt"), "hello")
			if c.old {
				a.host.RemoveStreamHandler(p2p.ProtoFilex3)
			}
			if out, err := b.SendFile(context.Background(), "alice", src); err == nil && out["state"] == store.StateDelivered {
				t.Fatalf("delivered: %v", out)
			}
			for deadline := time.Now().Add(patience); !isClosed(killed); time.Sleep(20 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatal("the file was never saved")
				}
				if h, _ := b.History("alice"); len(h) == 1 { // b may have asked for a protocol that a just stopped
					_, _ = b.RetryFile(context.Background(), "alice", hex.EncodeToString(h[0].ID))
				}
			}
			_ = a.Close()
			if body != "hello" {
				t.Fatalf("saved %q", body)
			}
			if c.empty {
				body = ""
			}
			writeFile(t, saved, body)

			again, err := New(Config{DataDir: snapshot, Listen: loopback, Downloads: a.cfg.Downloads})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = again.Close() })
			events, cancel := again.Subscribe()
			defer cancel()
			tellHints(t, b, again)
			have(t, again, b, 0, 1)
			h, err := b.History("alice")
			if err != nil || len(h) != 1 {
				t.Fatalf("%v %v", h, err)
			}
			for deadline := time.Now().Add(patience); ; time.Sleep(50 * time.Millisecond) { // the outbox may be at it already
				if h, _ = b.History("alice"); h[0].State == store.StateDelivered {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("still %s", h[0].State)
				}
				_, _ = b.RetryFile(context.Background(), "alice", hex.EncodeToString(h[0].ID))
			}
			have(t, again, b, 1, 1)
			got, _ := again.History(identityShort(b))
			if got[0].File.Path != saved || string(readFile(t, saved)) != "hello" || string(got[0].ID) != string(h[0].ID) {
				t.Fatalf("item %+v", got[0])
			}
			waitEvent(t, events, "file.done")
			waitEvent(t, events, "chat.message")
			ended(t, again, b, src)
			sends(t, b, src) // that was the end of it: the same file is a new one now
			have(t, again, b, 2, 2)
		})
	}
}

func isClosed(ch chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}
