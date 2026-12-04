package filex

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"lukechampine.com/blake3"

	"github.com/marinohq/beluga/beluga-go/internal/wire"
)

// Window is the number of outstanding CHUNK_REQs.
const Window = 8

// DefaultMaxSize is the local size limit for incoming files (4 GiB).
const DefaultMaxSize = 4 << 30

var (
	// ErrDeclined means the receiver refused the offer.
	ErrDeclined = errors.New("filex: peer declined the file")
	// ErrNotAccepted means the receiver ended the transfer before it answered the offer: it is busy, short of disk space,
	// or gone. Nothing was sent; the file can go later.
	ErrNotAccepted = errors.New("filex: the offer was not answered")
	// ErrBusy: this side ends a transfer before answering, so that the sender tries again later.
	ErrBusy = errors.New("filex: not now")
	// ErrCorrupt means the receiver's BLAKE3 check failed.
	ErrCorrupt = errors.New("filex: BLAKE3 mismatch")
	// ErrProtocol means the peer broke the transfer rules.
	ErrProtocol = errors.New("filex: protocol violation")
)

// Progress reports bytes done out of total.
type Progress func(done, total uint64)

// Deadliner is implemented by libp2p streams; filex extends the deadline before each step.
type Deadliner interface {
	ExtendDeadline()
}

func step(rw io.ReadWriter) {
	if d, ok := rw.(Deadliner); ok {
		d.ExtendDeadline()
	}
}

// AcceptTimeout is how long a sender waits for FILE_ACCEPT: the receiver may ask its user first (§5.3, 0.2.0).
const AcceptTimeout = 10 * time.Minute

// doneTimeout is how long a sender that served everything waits for FILE_DONE.
const doneTimeout = 2 * time.Minute

// LongWaiter is implemented by streams that can hold one read open for longer than a normal step.
type LongWaiter interface {
	WaitDeadline(d time.Duration)
}

func waitLong(rw io.ReadWriter, d time.Duration) {
	if w, ok := rw.(LongWaiter); ok {
		w.WaitDeadline(d)
	}
}

func send(rw io.ReadWriter, b wire.Body) error {
	env, err := wire.NewEnvelope(b)
	if err != nil {
		return err
	}
	return wire.WriteMessage(rw, env)
}

func sameFile(o *wire.FileOffer, id []byte) error {
	if subtle.ConstantTimeCompare(o.FileID, id) != 1 {
		return fmt.Errorf("%w: file_id does not match the offer", ErrProtocol)
	}
	return nil
}

func hashFile(f *os.File) (uint64, []byte, error) {
	h := blake3.New(32, nil)
	n, err := io.Copy(h, f)
	if err != nil {
		return 0, nil, fmt.Errorf("filex: hash: %w", err)
	}
	return uint64(n), h.Sum(nil), nil //nolint:gosec // io.Copy never returns a negative count
}

// SendFile offers path under id, the conversation item's ID (§5.5: both sides' items share it), and serves chunk
// requests until the receiver reports its result. A nil id picks a random one.
func SendFile(rw io.ReadWriter, id []byte, path string, progress Progress) (*wire.FileOffer, error) {
	name := filepath.Base(path)
	if !wire.ValidFileName(name) {
		return nil, fmt.Errorf("filex: file name not allowed")
	}
	f, err := os.Open(path) //nolint:gosec // the local user chose this file
	if err != nil {
		return nil, fmt.Errorf("filex: %w", err)
	}
	defer func() { _ = f.Close() }()
	return sendOpen(rw, f, id, name, progress)
}

// sendOpen offers the open file f under name and id (random if nil) and serves it (§5.3 from the sender's side).
func sendOpen(rw io.ReadWriter, f *os.File, id []byte, name string, progress Progress) (*wire.FileOffer, error) {
	if id == nil {
		id = make([]byte, wire.IDLen)
		if _, err := rand.Read(id); err != nil {
			return nil, fmt.Errorf("filex: %w", err)
		}
	} else if len(id) != wire.IDLen {
		return nil, fmt.Errorf("filex: a file ID is %d bytes", wire.IDLen)
	}
	size, digest, err := hashFile(f)
	if err != nil {
		return nil, err
	}
	offer := &wire.FileOffer{FileID: id, Name: name, Size: size, ChunkSize: wire.DefaultChunk, BLAKE3: digest}
	step(rw)
	if err := send(rw, offer); err != nil {
		return nil, err
	}
	waitLong(rw, AcceptTimeout)
	env, err := wire.ReadMessage(rw)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrNotAccepted, err)
	}
	acc, err := wire.Expect[wire.FileAccept](env)
	if err != nil {
		return nil, err
	}
	if err := sameFile(offer, acc.FileID); err != nil {
		return nil, err
	}
	if !acc.Accept {
		return nil, ErrDeclined
	}
	var sent uint64
	buf := make([]byte, offer.ChunkSize)
	for {
		if sent >= size {
			waitLong(rw, doneTimeout) // the receiver saves the file before it says FILE_DONE
		} else {
			step(rw)
		}
		env, err := wire.ReadMessage(rw)
		if err != nil {
			return nil, fmt.Errorf("filex: read request: %w", err)
		}
		if env.T == wire.TypeFileDone {
			done, err := wire.Expect[wire.FileDone](env)
			if err != nil {
				return nil, err
			}
			if err := sameFile(offer, done.FileID); err != nil {
				return nil, err
			}
			if !done.OK {
				return nil, ErrCorrupt
			}
			return offer, nil
		}
		req, err := wire.Expect[wire.ChunkReq](env)
		if err != nil {
			return nil, err
		}
		if err := sameFile(offer, req.FileID); err != nil {
			return nil, err
		}
		if req.Index >= offer.Chunks() {
			return nil, fmt.Errorf("%w: chunk index out of range", ErrProtocol)
		}
		n := offer.ChunkLen(req.Index)
		if _, err := f.ReadAt(buf[:n], int64(req.Index*offer.ChunkSize)); err != nil { //nolint:gosec // bounded by size
			return nil, fmt.Errorf("filex: file changed while sending: %w", err)
		}
		if err := send(rw, &wire.Chunk{FileID: offer.FileID, Index: req.Index, Data: buf[:n]}); err != nil {
			return nil, err
		}
		sent += n
		if progress != nil {
			progress(sent, size)
		}
	}
}

// ReceiveFile accepts an offer within maxSize, pulls every chunk, verifies BLAKE3 and saves the
// file under dest. It returns the final path.
func ReceiveFile(rw io.ReadWriter, dest string, maxSize uint64, progress Progress) (string, *wire.FileOffer, error) {
	step(rw)
	env, err := wire.ReadMessage(rw)
	if err != nil {
		return "", nil, fmt.Errorf("filex: read offer: %w", err)
	}
	offer, err := wire.Expect[wire.FileOffer](env)
	if err != nil {
		return "", nil, err
	}
	return ReceiveOffer(rw, offer, dest, maxSize, progress, nil)
}

// Decline refuses an offer the caller already read (FILE_ACCEPT false) and returns an error naming why, for the
// receiver's own logs. The sender only learns that the file was declined.
func Decline(rw io.ReadWriter, offer *wire.FileOffer, why string) error {
	if err := send(rw, &wire.FileAccept{FileID: offer.FileID, Accept: false}); err != nil {
		return err
	}
	return fmt.Errorf("%w: %s", ErrWeDeclined, why)
}

// ErrWeDeclined: this side refused an offer and told the sender. The stream should be closed, not reset, so the
// sender reads the answer (a reset can overtake it, and the sender would then try again).
var ErrWeDeclined = errors.New("filex: declined")

// ErrDoneNotSent: the file was saved and kept, but the sender left before it could be told, so it will send it again.
var ErrDoneNotSent = errors.New("filex: saved, but the sender left")

// AlreadyHave answers an offer for a file this side already has: accepted, and done without pulling a chunk.
func AlreadyHave(rw io.ReadWriter, offer *wire.FileOffer) error {
	if err := send(rw, &wire.FileAccept{FileID: offer.FileID, Accept: true}); err != nil {
		return err
	}
	return send(rw, &wire.FileDone{FileID: offer.FileID, OK: true})
}

// Matches reports whether the file at path is the one o offers: a regular file of that size and hash.
func Matches(path string, o *wire.FileOffer) bool {
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() || uint64(fi.Size()) != o.Size { //nolint:gosec // sizes are ≥ 0
		return false
	}
	f, err := os.Open(path) //nolint:gosec // where this side saved it
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	size, digest, err := hashFile(f)
	return err == nil && size == o.Size && subtle.ConstantTimeCompare(digest, o.BLAKE3) == 1
}

// Goodbye is the end of a stream that the receiver listens for: a sender that heard FILE_DONE closes it in good order,
// and one that gave up, broke or died mostly doesn't.
type Goodbye struct {
	ended chan bool
	early bool
}

// ListenForClose starts to listen on r, from which nothing is expected any more. Call it before FILE_DONE goes out.
func ListenForClose(r io.Reader) *Goodbye {
	g := &Goodbye{ended: make(chan bool, 1)}
	go func() {
		n, err := r.Read(make([]byte, 1))
		g.ended <- n == 0 && errors.Is(err, io.EOF)
	}()
	return g
}

// Mark is called just before FILE_DONE goes out: a stream that has ended by then didn't end because of it.
func (g *Goodbye) Mark() {
	select {
	case <-g.ended:
		g.early = true
	default:
	}
}

// Heard waits for the sender to close the stream in good order after FILE_DONE.
func (g *Goodbye) Heard(ctx context.Context, d time.Duration) bool {
	if g.early {
		return false
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case clean := <-g.ended:
		return clean
	case <-t.C:
	case <-ctx.Done():
	}
	return false
}

// syncEvery bounds how much is left to write to the disk at the end, while the sender waits for FILE_DONE.
const syncEvery = 32 << 20

// ReceiveOffer continues a transfer whose FILE_OFFER the caller already read (a browse stream, §5.4). FILE_DONE goes
// out last: after the file was verified, saved under dest, and kept (the caller recorded it; nil for nothing to
// record). If saving or keeping fails, nothing stays on disk and the sender hears no FILE_DONE, so it sends the file
// again.
func ReceiveOffer(
	rw io.ReadWriter, offer *wire.FileOffer, dest string, maxSize uint64, progress Progress, keep func(path string) error,
) (string, *wire.FileOffer, error) {
	if offer.Size > maxSize {
		return "", offer, Decline(rw, offer, "above the local size limit")
	}
	if err := send(rw, &wire.FileAccept{FileID: offer.FileID, Accept: true}); err != nil {
		return "", offer, err
	}
	suffix := make([]byte, 8)
	if _, err := rand.Read(suffix); err != nil {
		return "", offer, fmt.Errorf("filex: %w", err)
	}
	part := filepath.Join(dest, "."+hex.EncodeToString(suffix)+".part")
	f, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // random name in dest
	if err != nil {
		return "", offer, fmt.Errorf("filex: %w", err)
	}
	defer func() {
		_ = f.Close()
		_ = os.Remove(part)
	}()
	h := blake3.New(32, nil)
	var got, next uint64
	var pending []uint64
	unsynced := 0
	chunks := offer.Chunks()
	for next < chunks || len(pending) > 0 {
		for next < chunks && len(pending) < Window {
			if err := send(rw, &wire.ChunkReq{FileID: offer.FileID, Index: next}); err != nil {
				return "", offer, err
			}
			pending = append(pending, next)
			next++
		}
		step(rw)
		env, err := wire.ReadMessage(rw)
		if err != nil {
			return "", offer, fmt.Errorf("filex: read chunk: %w", err)
		}
		ch, err := wire.Expect[wire.Chunk](env)
		if err != nil {
			return "", offer, err
		}
		if err := sameFile(offer, ch.FileID); err != nil {
			return "", offer, err
		}
		want := pending[0]
		pending = pending[1:]
		if ch.Index != want || uint64(len(ch.Data)) != offer.ChunkLen(want) {
			return "", offer, fmt.Errorf("%w: unexpected chunk", ErrProtocol)
		}
		_, _ = h.Write(ch.Data)
		if _, err := f.Write(ch.Data); err != nil {
			return "", offer, fmt.Errorf("filex: write: %w", err)
		}
		got += uint64(len(ch.Data))
		if unsynced += len(ch.Data); unsynced >= syncEvery {
			unsynced = 0
			if err := f.Sync(); err != nil {
				return "", offer, fmt.Errorf("filex: write: %w", err)
			}
		}
		if progress != nil {
			progress(got, offer.Size)
		}
	}
	if subtle.ConstantTimeCompare(h.Sum(nil), offer.BLAKE3) != 1 {
		if err := send(rw, &wire.FileDone{FileID: offer.FileID, OK: false}); err != nil {
			return "", offer, err
		}
		return "", offer, ErrCorrupt
	}
	if err := f.Sync(); err != nil {
		return "", offer, fmt.Errorf("filex: %w", err)
	}
	if err := f.Close(); err != nil { // Windows can't rename an open file
		return "", offer, fmt.Errorf("filex: %w", err)
	}
	final, err := save(part, dest, offer.Name)
	if err != nil {
		return "", offer, err
	}
	if keep != nil {
		if err := keep(final); err != nil {
			_ = os.Remove(final)
			return "", offer, err
		}
	}
	step(rw)
	if err := send(rw, &wire.FileDone{FileID: offer.FileID, OK: true}); err != nil {
		return final, offer, fmt.Errorf("%w: %w", ErrDoneNotSent, err)
	}
	return final, offer, nil
}
