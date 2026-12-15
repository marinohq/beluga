package node

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p/core/network"
	"lukechampine.com/blake3"

	"github.com/marinohq/beluga/beluga-go/internal/filex"
	"github.com/marinohq/beluga/beluga-go/internal/p2p"
	"github.com/marinohq/beluga/beluga-go/internal/store"
	"github.com/marinohq/beluga/beluga-go/internal/wire"
)

func writeFile(t *testing.T, path, text string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil { //nolint:gosec // test temp file
		t.Fatal(err)
	}
	return path
}

// sendOnly offers path from b to a and serves it until FILE_DONE, and leaves the stream open: what a sender has done that
// breaks off before it recorded the delivery.
func sendOnly(t *testing.T, b, a *Node, path string) stream {
	t.Helper()
	s, err := b.open(context.Background(), a.id.PublicKey(), a.Hints(), p2p.ProtoFilex)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := filex.SendFile(s, nil, path, nil); err != nil {
		t.Fatal(err)
	}
	return s
}

func reset(s stream) { _ = s.(p2pStream).Reset() }

// have checks how many file items a has from b, and how many files are in its downloads folder.
func have(t *testing.T, a, b *Node, items, files int) {
	t.Helper()
	h, err := a.History(identityShort(b))
	if err != nil {
		t.Fatal(err)
	}
	des, err := os.ReadDir(a.cfg.Downloads)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if len(h) != items || len(des) != files {
		t.Helper()
		t.Fatalf("%d items, %d files; want %d, %d", len(h), len(des), items, files)
	}
}

func sends(t *testing.T, b *Node, path string) {
	t.Helper()
	if out, err := b.SendFile(context.Background(), "alice", path); err != nil || out["state"] != store.StateDelivered {
		t.Helper()
		t.Fatalf("%v %v", out, err)
	}
}

// crash starts a node from a copy of n's data folder as it is on disk now, as after a kill: n didn't get to do anything
// more. n itself ends.
func crash(t *testing.T, n *Node) *Node {
	t.Helper()
	dir := t.TempDir()
	des, err := os.ReadDir(n.cfg.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range des {
		if d.Type().IsRegular() && d.Name() != "node.lock" { // Windows doesn't let a locked file be read
			if err := os.WriteFile(filepath.Join(dir, d.Name()), readFile(t, filepath.Join(n.cfg.DataDir, d.Name())), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	downloads := n.cfg.Downloads
	_ = n.Close()
	again, err := New(Config{DataDir: dir, Downloads: downloads, Listen: loopback})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = again.Close() })
	return again
}

// tellHints tells b where a is now, after a crash. b has noticed that the old connection is gone.
func tellHints(t *testing.T, b, a *Node) {
	t.Helper()
	_ = b.host.Network().ClosePeer(a.host.ID())
	if _, err := b.store.SetHints(context.Background(), a.id.PublicKey(), a.Hints()); err != nil {
		t.Fatal(err)
	}
}

// The file was saved and recorded, and the sender doesn't know it. It is offered again and isn't received a second
// time, once; after that end in good order the same file is a new one.
func TestLostDoneMakesNoSecondCopy(t *testing.T) {
	t.Parallel()
	a, b := newNode(t), newNode(t)
	befriend(t, a, b)
	src := writeFile(t, filepath.Join(t.TempDir(), "notes.txt"), "x")
	reset(sendOnly(t, b, a, src))
	have(t, a, b, 1, 1)
	reset(sendOnly(t, b, a, src)) // and again it doesn't know
	have(t, a, b, 1, 1)
	sends(t, b, src)
	have(t, a, b, 1, 1)
	sends(t, b, src)
	have(t, a, b, 2, 2)
	sends(t, b, src)
	have(t, a, b, 3, 3)
}

// The same when the receiver was killed right after it saved the file, and started again.
func TestLostDoneAcrossARestart(t *testing.T) {
	t.Parallel()
	a, b := newNode(t), newNode(t)
	befriend(t, a, b)
	src := writeFile(t, filepath.Join(t.TempDir(), "notes.txt"), "x")
	s := sendOnly(t, b, a, src) // FILE_DONE is out, and the sender hasn't said goodbye
	a = crash(t, a)
	reset(s)
	tellHints(t, b, a)
	have(t, a, b, 1, 1)
	sends(t, b, src)
	have(t, a, b, 1, 1)
	ended(t, a, b, src)
	a = crash(t, a) // answering it again was the end of it
	tellHints(t, b, a)
	sends(t, b, src)
	have(t, a, b, 2, 2)
}

// A file that ended in good order is a new one the next time, also after a restart.
func TestCleanEndIsForgotten(t *testing.T) {
	t.Parallel()
	a, b := newNode(t), newNode(t)
	befriend(t, a, b)
	src := writeFile(t, filepath.Join(t.TempDir(), "notes.txt"), "x")
	sends(t, b, src)
	ended(t, a, b, src)
	a = crash(t, a)
	tellHints(t, b, a)
	sends(t, b, src)
	have(t, a, b, 2, 2)
}

// ended waits until a knows how the transfer of src ended.
func ended(t *testing.T, a, b *Node, src string) {
	t.Helper()
	data := readFile(t, src)
	sum := blake3.Sum256(data)
	offer := &wire.FileOffer{Name: filepath.Base(src), Size: uint64(len(data)), BLAKE3: sum[:]}
	a.goodbyes.wait(context.Background(), goodbyeKey(b.id.PublicKey(), offer))
}

// Only the very file that is still there is not sent again.
func TestLostDoneButAnotherFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := writeFile(t, filepath.Join(dir, "notes.txt"), "x")
	for name, c := range map[string]struct {
		change func(t *testing.T, path string) // what happens to the received file
		send   string                          // what is sent next
		files  int                             // with the first one
	}{
		"deleted":         {func(t *testing.T, p string) { _ = os.Remove(p) }, src, 1},
		"changed":         {func(t *testing.T, p string) { writeFile(t, p, "y") }, src, 2},
		"another content": {nil, writeFile(t, filepath.Join(t.TempDir(), "notes.txt"), "y"), 2},
		"another size":    {nil, writeFile(t, filepath.Join(t.TempDir(), "notes.txt"), "xx"), 2},
		"another name":    {nil, writeFile(t, filepath.Join(t.TempDir(), "other.txt"), "x"), 2},
		"a link to it": {func(t *testing.T, p string) {
			_ = os.Rename(p, p+".moved")
			if err := os.Symlink(p+".moved", p); err != nil {
				t.Skip(err)
			}
		}, src, 3},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a, b := newNode(t), newNode(t)
			befriend(t, a, b)
			reset(sendOnly(t, b, a, src))
			h, err := a.History(identityShort(b))
			if err != nil || len(h) != 1 {
				t.Fatalf("%v %v", h, err)
			}
			if c.change != nil {
				c.change(t, h[0].File.Path)
			}
			sends(t, b, c.send)
			have(t, a, b, 2, c.files)
		})
	}
}

// What one contact sent says nothing about another's, and a contact that is removed takes it along.
func TestLostDoneIsPerContact(t *testing.T) {
	t.Parallel()
	a, b, c := newNode(t), newNode(t), newNode(t)
	befriend(t, a, b)
	befriend(t, a, c)
	src := writeFile(t, filepath.Join(t.TempDir(), "notes.txt"), "x")
	reset(sendOnly(t, b, a, src))
	sends(t, c, src)
	have(t, a, c, 1, 2)
	if _, err := a.RemoveContact(context.Background(), identityShort(b)); err != nil {
		t.Fatal(err)
	}
	// Removing closes the connection; b must not use it any more for the new invite.
	pid, err := p2p.PeerIDFromPub(a.id.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); len(b.host.Network().ConnsToPeer(pid)) > 0; {
		if time.Now().After(deadline) {
			t.Fatal("b still has a connection to a")
		}
		time.Sleep(5 * time.Millisecond)
	}
	befriend(t, a, b)
	sends(t, b, src)
	have(t, a, b, 1, 3)
}

// A sender that gives up resets the stream: closing it would look as if it had heard FILE_DONE.
func TestSenderThatGivesUpResets(t *testing.T) {
	t.Parallel()
	a, b := newNode(t), newNode(t)
	befriend(t, a, b)
	end := make(chan error, 1)
	onFilex(a, func(s network.Stream) {
		defer func() { _ = s.Close() }()
		env, err := wire.ReadMessage(s)
		if err != nil {
			end <- err
			return
		}
		o, _, _ := wire.ReadOffer(env)
		for _, m := range []wire.Body{&wire.FileAccept{FileID: o.FileID, Accept: true}, &wire.ChunkReq{FileID: o.FileID, Index: 9}} {
			e, _ := wire.NewEnvelope(m)
			_ = wire.WriteMessage(s, e)
		}
		_, err = s.Read(make([]byte, 1))
		end <- err
	})
	src := writeFile(t, filepath.Join(t.TempDir(), "notes.txt"), "x")
	if out, err := b.SendFile(context.Background(), "alice", src); err != nil || out["state"] != store.StateWaiting {
		t.Fatalf("%v %v", out, err)
	}
	if err := <-end; err == nil || errors.Is(err, io.EOF) {
		t.Fatalf("ended with %v", err)
	}
}

// A sender that couldn't record the delivery will send the file again, so it doesn't close the stream in good order either.
func TestSenderThatCannotRecordResets(t *testing.T) {
	t.Parallel()
	a, b := newNode(t), newNode(t)
	befriend(t, a, b)
	end := make(chan error, 1)
	onFilex(a, func(s network.Stream) {
		defer func() { _ = s.Close() }()
		env, err := wire.ReadMessage(s)
		if err != nil {
			end <- err
			return
		}
		o, _, _ := wire.ReadOffer(env)
		_ = b.store.Close() // the disk gave out
		_ = filex.AlreadyHave(s, o)
		_, err = s.Read(make([]byte, 1))
		end <- err
	})
	src := writeFile(t, filepath.Join(t.TempDir(), "notes.txt"), "x")
	_, _ = b.SendFile(context.Background(), "alice", src)
	if err := <-end; err == nil || errors.Is(err, io.EOF) {
		t.Fatalf("ended with %v", err)
	}
}

// Sending the same file twice at once makes two, whichever ends first.
func TestSameFileTwiceAtOnce(t *testing.T) {
	t.Parallel()
	a, b := newNode(t), newNode(t)
	befriend(t, a, b)
	src := writeFile(t, filepath.Join(t.TempDir(), "notes.txt"), "x")
	for range 10 {
		sends(t, b, src)
	}
	have(t, a, b, 10, 10)
	s := sendOnly(t, b, a, src) // not ended yet: the next one waits for its end
	go func() { time.Sleep(200 * time.Millisecond); _ = s.Close() }()
	sends(t, b, src)
	have(t, a, b, 12, 12)
}

// onFilex makes h answer file streams of both versions, as a test receiver.
func onFilex(n *Node, h network.StreamHandler) {
	n.host.SetStreamHandler(p2p.ProtoFilex, h)
	n.host.SetStreamHandler(p2p.ProtoFilex3, h)
}
