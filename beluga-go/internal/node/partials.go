package node

import (
	"bytes"
	"cmp"
	"context"
	"crypto/subtle"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/filex"
	"github.com/marinohq/beluga/beluga-go/internal/store"
	"github.com/marinohq/beluga/beluga-go/internal/wire"
)

// partials keeps one contact's broken incoming transfers for a resume (filex 0.3.0, spec §5.7), in the sealed store.
type partials struct {
	n   *Node
	pub []byte
}

func (n *Node) partials(pub []byte) partials { return partials{n: n, pub: pub} }

var _ filex.Partials = partials{}

// Find returns the partial file kept for o if the same contact offered the same file_id, size, chunk size and hash.
// One kept for a different offer under that file_id is removed.
func (p partials) Find(o *wire.FileOffer) (string, uint64) {
	got, ok, err := p.n.store.GetPartial(p.n.life, p.pub, o.FileID, time.Now())
	if err != nil || got.Path == "" {
		return "", 0
	}
	if !ok || got.Size != o.Size || got.ChunkSize != o.ChunkSize || subtle.ConstantTimeCompare(got.BLAKE3, o.BLAKE3) != 1 {
		p.remove(o, got.Path) // expired, or another file under that ID: it can't be resumed
		return "", 0
	}
	return got.Path, got.Chunks
}

func (p partials) Keep(o *wire.FileOffer, path string, chunks uint64) error {
	return p.n.store.PutPartial(p.n.life, p.pub, o.FileID, store.Partial{
		Path: path, Chunks: chunks, Size: o.Size, ChunkSize: o.ChunkSize, BLAKE3: bytes.Clone(o.BLAKE3),
		AtMS: time.Now().UnixMilli(),
	})
}

func (p partials) Drop(o *wire.FileOffer) {
	if err := p.n.store.DropPartial(p.n.life, p.pub, o.FileID); err != nil {
		slog.Debug("could not forget a partial file", "err", err)
	}
}

// forget removes the partial file kept for o, if any: the user declined it.
func (p partials) forget(o *wire.FileOffer) {
	if got, _, err := p.n.store.GetPartial(p.n.life, p.pub, o.FileID, time.Now()); err == nil && got.Path != "" {
		p.remove(o, got.Path)
	}
}

func (p partials) remove(o *wire.FileOffer, path string) {
	removePartial(path)
	p.Drop(o)
}

func removePartial(path string) {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		slog.Debug("a partial file could not be removed", "err", err)
	}
}

// sweepPartials removes the partial files that are too old to resume, and returns the paths of the others, which a
// start must leave where they are.
func (n *Node) sweepPartials() map[string]bool {
	old, err := n.store.Partials(n.life, nil, time.Now(), true)
	if err != nil {
		slog.Debug("could not read the partial files", "err", err)
	}
	for _, path := range old {
		removePartial(path)
	}
	keep := map[string]bool{}
	live, _ := n.store.Partials(n.life, nil, time.Now(), false) //nolint:errcheck // nothing kept: the sweep removes them
	for _, path := range live {
		keep[path] = true
	}
	return keep
}

// sweepEvery is how often a running node removes what it kept only for a while.
const sweepEvery = time.Hour

// runSweep removes partial files that are too old to resume, and forgets received files too old to be offered again. A
// start does that too, but a node may run for months.
func (n *Node) runSweep(ctx context.Context) {
	t := time.NewTicker(cmp.Or(n.cfg.sweepEvery, sweepEvery))
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		n.sweepPartials()
		if err := n.store.DropExpired(ctx, time.Now()); err != nil {
			slog.Debug("could not forget old received files", "err", err)
		}
	}
}

// removePartialsOf removes the partial files of a contact that is being removed.
func (n *Node) removePartialsOf(pub []byte) {
	paths, err := n.store.Partials(n.life, pub, time.Now(), false)
	if err != nil {
		return
	}
	for _, path := range paths {
		removePartial(path)
	}
}

// What a file is meant as (spec §5.7), by name in the local API and the store, by number on the wire.
var kindNames = []string{"file", "image", "voice", "video"}

func kindName(k uint64) string {
	if k < uint64(len(kindNames)) {
		return kindNames[k]
	}
	return "file"
}

func kindNumber(name string) (uint64, bool) {
	for i, n := range kindNames {
		if n == name {
			return uint64(i), true //nolint:gosec // a small index
		}
	}
	return 0, false
}

// kindOf is what a file item is meant as: what the sender or the user said, else what its name's media type says.
func kindOf(f *store.File) string {
	if _, ok := kindNumber(f.Kind); ok {
		return f.Kind
	}
	switch m := mimeOf(f.Name); {
	case strings.HasPrefix(m, "image/"):
		return "image"
	case strings.HasPrefix(m, "video/"):
		return "video"
	}
	return "file"
}

// mediaOf is what a 0.3.0 offer says about a file item (spec §5.7). It sends no preview yet.
func mediaOf(f *store.File) wire.Media {
	k, _ := kindNumber(kindOf(f))
	return wire.Media{Kind: k, Mime: mimeOf(f.Name), DurationMS: f.DurationMS, Thumb: []byte{}}
}

// mediaForName is what a shared folder's 0.3.0 offer says about a file of this name.
func mediaForName(name string) wire.Media {
	return mediaOf(&store.File{Name: name})
}
