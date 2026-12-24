package filex

import (
	"bytes"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/marinohq/beluga/beluga-go/internal/wire"
)

// memParts is a Partials in memory.
type memParts struct {
	mu     sync.Mutex
	path   string
	chunks uint64
}

func (p *memParts) Find(*wire.FileOffer) (string, uint64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.path, p.chunks
}

func (p *memParts) Keep(_ *wire.FileOffer, path string, chunks uint64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.path, p.chunks = path, chunks
	return nil
}

func (p *memParts) Drop(*wire.FileOffer) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.path, p.chunks = "", 0
}

func bigFile(t *testing.T, chunks int) (string, []byte) {
	t.Helper()
	data := make([]byte, chunks*wire.DefaultChunk-100)
	for i := range data {
		data[i] = byte(i * 7)
	}
	src := filepath.Join(t.TempDir(), "voice.ogg")
	if err := os.WriteFile(src, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return src, data
}

// recvOnce runs one attempt: a sender with media on one end, ReceiveOfferWith on the other. limit cuts the stream
// after that many chunks reached the receiver (0 never). It returns the saved path, the chunk indices the sender
// served, and the error.
func recvOnce(t *testing.T, src, dest string, id []byte, parts Partials, limit int) (string, []uint64, error) {
	t.Helper()
	a, b := tcpPair(t)
	var served []uint64
	var mu sync.Mutex
	media := &wire.Media{Kind: wire.KindVoice, Mime: "audio/ogg", DurationMS: 4200, Thumb: []byte{}}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = SendFileWith(a, id, src, media, func(at, _ uint64) {
			mu.Lock()
			served = append(served, (at-1)/wire.DefaultChunk)
			mu.Unlock()
		})
		_ = a.Close()
	}()
	env, err := wire.ReadMessage(b)
	if err != nil {
		t.Fatal(err)
	}
	if env.T != wire.TypeFileOffer3 {
		t.Fatalf("offer type %d, want the 0.3.0 one", env.T)
	}
	offer, m, err := wire.ReadOffer(env)
	if err != nil || m == nil || m.Kind != wire.KindVoice || m.DurationMS != 4200 || m.Mime != "audio/ogg" {
		t.Fatalf("offer %v %+v", err, m)
	}
	var rw io.ReadWriter = b
	if limit > 0 {
		rw = &writeCut{Conn: b, left: limit}
	}
	path, _, err := ReceiveOfferWith(rw, offer, dest, Receiver{MaxSize: 1 << 30, Parts: parts})
	_ = b.Close()
	<-done
	mu.Lock()
	defer mu.Unlock()
	return path, append([]uint64(nil), served...), err
}

// writeCut lets left writes of the receiver through (its CHUNK_REQs), then the stream breaks.
type writeCut struct {
	net.Conn
	left int
}

func (c *writeCut) Write(b []byte) (int, error) {
	if c.left <= 0 {
		return 0, io.ErrClosedPipe
	}
	c.left--
	return c.Conn.Write(b)
}

// tcpPair is a connected pair over loopback: unlike net.Pipe it buffers, as streams do, so that requests and chunks
// can be in flight at once.
func tcpPair(t *testing.T) (net.Conn, net.Conn) {
	t.Helper()
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	got := make(chan net.Conn, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			got <- nil
			return
		}
		got <- c
	}()
	a, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	b := <-got
	if b == nil {
		t.Fatal("accept failed")
	}
	return a, b
}

// A transfer that broke goes on from where it stopped: the chunks already on disk are not sent again, and the file
// that comes out is the sender's.
func TestResumeAfterBreak(t *testing.T) {
	t.Parallel()
	const total = 40
	src, data := bigFile(t, total)
	dest := t.TempDir()
	id := bytes.Repeat([]byte{7}, wire.IDLen)
	parts := &memParts{}

	// The receiver reads one whole message per Read call on a pipe, so cutting after n reads keeps n messages.
	_, _, err := recvOnce(t, src, dest, id, parts, 20)
	if err == nil {
		t.Fatal("the first attempt should break")
	}
	if parts.path == "" || parts.chunks == 0 || parts.chunks >= total {
		t.Fatalf("nothing kept to resume from: %q %d", parts.path, parts.chunks)
	}
	keptChunks := parts.chunks
	if _, err := os.Stat(parts.path); err != nil {
		t.Fatalf("the partial file is gone: %v", err)
	}

	path, served, err := recvOnce(t, src, dest, id, parts, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range served {
		if i < keptChunks {
			t.Fatalf("chunk %d was sent again, %d were kept", i, keptChunks)
		}
	}
	if uint64(len(served)) != total-keptChunks {
		t.Fatalf("served %d chunks, want %d", len(served), total-keptChunks)
	}
	got, err := os.ReadFile(path) //nolint:gosec // test temp file
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("the resumed file differs from the sender's (%v)", err)
	}
	if parts.path != "" {
		t.Fatal("the partial file is still recorded after the file was saved")
	}
	if des, _ := os.ReadDir(dest); len(des) != 1 {
		t.Fatalf("left behind: %v", des)
	}
}

// A kept part whose bytes were changed fails the hash at the end; the partial file goes, and the next attempt
// starts from zero.
func TestResumeOfBadPartStartsOver(t *testing.T) {
	t.Parallel()
	const total = 20
	src, data := bigFile(t, total)
	dest := t.TempDir()
	id := bytes.Repeat([]byte{8}, wire.IDLen)
	parts := &memParts{}
	if _, _, err := recvOnce(t, src, dest, id, parts, 12); err == nil {
		t.Fatal("the first attempt should break")
	}
	f, err := os.OpenFile(parts.path, os.O_WRONLY, 0o600) //nolint:gosec // test temp file
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteAt([]byte("bad"), 10); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	if _, _, err := recvOnce(t, src, dest, id, parts, 0); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("got %v, want the hash at the end to fail", err)
	}
	if parts.path != "" {
		t.Fatal("a partial file that failed the hash is still recorded")
	}
	path, served, err := recvOnce(t, src, dest, id, parts, 0)
	if err != nil || len(served) != total {
		t.Fatalf("%v, served %d of %d", err, len(served), total)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, data) { //nolint:gosec // test temp file
		t.Fatal("the file differs from the sender's")
	}
}

// A partial file kept for more chunks than it holds on disk is not trusted: the transfer starts from zero.
func TestResumeOfShortPartStartsOver(t *testing.T) {
	t.Parallel()
	src, data := bigFile(t, 6)
	dest := t.TempDir()
	short := filepath.Join(dest, ".0000000000000000.part")
	if err := os.WriteFile(short, data[:100], 0o600); err != nil {
		t.Fatal(err)
	}
	parts := &memParts{path: short, chunks: 3}
	path, served, err := recvOnce(t, src, dest, bytes.Repeat([]byte{9}, wire.IDLen), parts, 0)
	if err != nil || len(served) != 6 {
		t.Fatalf("%v, served %d of 6", err, len(served))
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, data) { //nolint:gosec // test temp file
		t.Fatal("the file differs from the sender's")
	}
	if _, err := os.Stat(short); !os.IsNotExist(err) {
		t.Fatal("the unusable partial file is still there")
	}
}
