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

// SendFile offers path under id, the conversation item's ID (§5.6: both sides' items share it), and serves chunk
// requests until the receiver reports its result. A nil id picks a random one. It sends the 0.2.0 offer.
func SendFile(rw io.ReadWriter, id []byte, path string, progress Progress) (*wire.FileOffer, error) {
	return SendFileWith(rw, id, path, nil, progress)
}

// SendFileWith is SendFile with the 0.3.0 offer when media is set (spec §5.7), for a stream on /beluga/filex/0.3.0.
func SendFileWith(rw io.ReadWriter, id []byte, path string, media *wire.Media, progress Progress) (*wire.FileOffer, error) {
	name := filepath.Base(path)
	if !wire.ValidFileName(name) {
		return nil, fmt.Errorf("filex: file name not allowed")
	}
	f, err := os.Open(path) //nolint:gosec // the local user chose this file
	if err != nil {
		return nil, fmt.Errorf("filex: %w", err)
	}
	defer func() { _ = f.Close() }()
	return sendOpen(rw, f, id, name, media, progress)
}

// sendOpen offers the open file f under name and id (random if nil) and serves it (§5.3 from the sender's side): with
// the 0.3.0 offer when media is set (§5.7).
func sendOpen(rw io.ReadWriter, f *os.File, id []byte, name string, media *wire.Media, progress Progress) (*wire.FileOffer, error) {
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
	if err := send(rw, wire.OfferBody(offer, media)); err != nil {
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
	// The receiver requests in ascending order and may start anywhere (a resume, §5.7), so the end has come when the
	// last chunk was served; an empty file has none.
	servedLast := offer.Chunks() == 0
	buf := make([]byte, offer.ChunkSize)
	for {
		if servedLast {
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
		servedLast = servedLast || req.Index == offer.Chunks()-1
		if progress != nil {
			progress(min(req.Index*offer.ChunkSize+n, size), size)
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
	offer, _, err := wire.ReadOffer(env)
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
	return ReceiveOfferWith(rw, offer, dest, Receiver{MaxSize: maxSize, Progress: progress, Keep: keep})
}

// Partials keeps the partial files of broken transfers, so that the same offer again resumes (spec §5.7). One value
// serves one contact.
type Partials interface {
	// Find returns the partial file kept for o and how many chunks from its start are on disk, or "" for none.
	Find(o *wire.FileOffer) (path string, chunks uint64)
	// Keep records that path holds o's first chunks chunks, and that they are on disk.
	Keep(o *wire.FileOffer, path string, chunks uint64) error
	// Drop forgets o's partial file. The caller removes the file.
	Drop(o *wire.FileOffer)
}

// Receiver is what the caller of ReceiveOfferWith does with an incoming file. All but MaxSize may be nil.
type Receiver struct {
	MaxSize  uint64
	Progress Progress
	// Saving is told the final path just before the file gets there, so that a crash at any point finds it noted. An
	// error ends the transfer. If the transfer then fails, nothing is at that path.
	Saving func(path string) error
	// Keep records the file that is now at path. FILE_DONE goes out after it; an error removes the file.
	Keep func(path string) error
	// Parts keeps the partial file when the transfer breaks, and finds it for a resume (spec §5.7). Only a stream on
	// /beluga/filex/0.3.0 may resume: a 0.2.0 sender waits for FILE_DONE only after it served every byte.
	Parts Partials
}

// ReceiveOfferWith is ReceiveOffer with everything a Receiver can do.
func ReceiveOfferWith(rw io.ReadWriter, offer *wire.FileOffer, dest string, r Receiver) (string, *wire.FileOffer, error) {
	parts, progress := r.Parts, r.Progress
	if offer.Size > r.MaxSize {
		if parts != nil {
			forget(parts, offer)
		}
		return "", offer, Decline(rw, offer, "above the local size limit")
	}
	if err := send(rw, &wire.FileAccept{FileID: offer.FileID, Accept: true}); err != nil {
		return "", offer, err
	}
	chunks := offer.Chunks()
	h := blake3.New(32, nil)
	f, part, next := resume(parts, offer, h)
	if f == nil {
		suffix := make([]byte, 8)
		if _, err := rand.Read(suffix); err != nil {
			return "", offer, fmt.Errorf("filex: %w", err)
		}
		part = filepath.Join(dest, "."+hex.EncodeToString(suffix)+".part")
		var err error
		f, err = os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // random name in dest
		if err != nil {
			return "", offer, fmt.Errorf("filex: %w", err)
		}
		if parts != nil {
			// Known before a byte is written, so that a start after a crash doesn't sweep it away.
			if err := parts.Keep(offer, part, 0); err != nil {
				parts = nil
			}
		}
	}
	written := next // chunks on disk, from the start; they arrive in the order they were requested
	kept := false   // the partial file stays for a resume
	defer func() {
		_ = f.Close()
		if !kept {
			_ = os.Remove(part)
			if parts != nil {
				parts.Drop(offer)
			}
		}
	}()
	// broke ends a transfer that a resume can finish: the stream failed, not the file or the peer's rules.
	broke := func(err error) (string, *wire.FileOffer, error) {
		if parts != nil && written > 0 && f.Sync() == nil && parts.Keep(offer, part, written) == nil {
			kept = true
		}
		return "", offer, err
	}
	got := next * offer.ChunkSize
	var pending []uint64
	unsynced := 0
	for next < chunks || len(pending) > 0 {
		for next < chunks && len(pending) < Window {
			if err := send(rw, &wire.ChunkReq{FileID: offer.FileID, Index: next}); err != nil {
				return broke(err)
			}
			pending = append(pending, next)
			next++
		}
		step(rw)
		env, err := wire.ReadMessage(rw)
		if err != nil {
			return broke(fmt.Errorf("filex: read chunk: %w", err))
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
		written++
		got += uint64(len(ch.Data))
		if unsynced += len(ch.Data); unsynced >= syncEvery {
			unsynced = 0
			if err := f.Sync(); err != nil {
				return "", offer, fmt.Errorf("filex: write: %w", err)
			}
			if parts != nil {
				_ = parts.Keep(offer, part, written) // best effort: a resume from an older count only asks for more
			}
		}
		if progress != nil {
			progress(got, offer.Size)
		}
	}
	if subtle.ConstantTimeCompare(h.Sum(nil), offer.BLAKE3) != 1 {
		// The partial file goes too (deferred): the next attempt starts from zero.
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
	final, err := saveWith(createNew, part, dest, offer.Name, r.Saving)
	if err != nil {
		return "", offer, err
	}
	if r.Keep != nil {
		if err := r.Keep(final); err != nil {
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

// resume opens the partial file parts keeps for o, if it still holds what was recorded: it hashes the kept chunks
// into h, cuts off anything written after them, and returns the file positioned at their end and the next chunk to
// request. A partial file that can't be used is removed and forgotten. It returns a nil file when there is nothing to
// resume.
func resume(parts Partials, o *wire.FileOffer, h io.Writer) (*os.File, string, uint64) {
	if parts == nil {
		return nil, "", 0
	}
	path, k := parts.Find(o)
	if path == "" {
		return nil, "", 0
	}
	if k == 0 || k >= o.Chunks() {
		forgetAt(parts, o, path)
		return nil, "", 0
	}
	keepLen := int64(k * o.ChunkSize) //nolint:gosec // k < chunks, so this is below the offer's size
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() < keepLen {
		forgetAt(parts, o, path)
		return nil, "", 0
	}
	f, err := os.OpenFile(path, os.O_RDWR, 0o600) //nolint:gosec // a path this side made and recorded
	if err != nil {
		forgetAt(parts, o, path)
		return nil, "", 0
	}
	if _, err := io.Copy(h, io.NewSectionReader(f, 0, keepLen)); err == nil {
		if err = f.Truncate(keepLen); err == nil {
			if _, err = f.Seek(keepLen, io.SeekStart); err == nil {
				return f, path, k
			}
		}
	}
	_ = f.Close()
	forgetAt(parts, o, path)
	return nil, "", 0
}

// forget removes and forgets o's partial file, if one is kept (an offer that was declined, §5.7).
func forget(parts Partials, o *wire.FileOffer) {
	if path, _ := parts.Find(o); path != "" {
		forgetAt(parts, o, path)
	}
}

func forgetAt(parts Partials, o *wire.FileOffer, path string) {
	_ = os.Remove(path)
	parts.Drop(o)
}
