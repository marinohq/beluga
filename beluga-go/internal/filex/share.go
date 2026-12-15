package filex

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/marinohq/beluga/beluga-go/internal/wire"
)

// ShareConfigFile holds the node's shared folder and who may browse it (spec/local-api.md).
const ShareConfigFile = "share.json"

// ShareFailed is a SHARE_ERROR answer from the owner.
type ShareFailed struct{ Code uint64 }

func (e *ShareFailed) Error() string {
	switch e.Code {
	case wire.ShareNotShared:
		return "nothing shared with you"
	case wire.ShareNotFound:
		return "not found"
	case wire.ShareNotDir:
		return "not a directory"
	case wire.ShareIsDir:
		return "is a directory"
	}
	return fmt.Sprintf("share error %d", e.Code)
}

// IsShareRequest reports whether t opens a browse stream (§5.4) rather than a file offer (§5.3).
func IsShareRequest(t uint64) bool {
	return t == wire.TypeShareWalk || t == wire.TypeShareReaddir || t == wire.TypeShareRead
}

// ShareConfig is the node's one read-only shared folder and the contacts allowed to browse it.
type ShareConfig struct {
	path    string
	mu      sync.Mutex
	root    string
	allowed map[string]bool // hex public keys
}

type shareFile struct {
	Root    *string  `json:"root"`
	Allowed []string `json:"allowed"`
}

// LoadShareConfig reads <dataDir>/share.json; a missing file means nothing is shared.
func LoadShareConfig(dataDir string) (*ShareConfig, error) {
	c := &ShareConfig{path: filepath.Join(dataDir, ShareConfigFile), allowed: map[string]bool{}}
	data, err := os.ReadFile(c.path)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return nil, fmt.Errorf("share config: %w", err)
	}
	var f shareFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("share config: %w", err)
	}
	if f.Root != nil {
		c.root = *f.Root
	}
	for _, a := range f.Allowed {
		c.allowed[a] = true
	}
	return c, nil
}

func (c *ShareConfig) save() error {
	f := shareFile{Allowed: []string{}}
	if c.root != "" {
		f.Root = &c.root
	}
	for a := range c.allowed {
		f.Allowed = append(f.Allowed, a)
	}
	slices.Sort(f.Allowed)
	data, err := json.Marshal(f)
	if err != nil {
		return err
	}
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("share config: %w", err)
	}
	return os.Rename(tmp, c.path)
}

// SetRoot shares dir (an absolute directory), or stops sharing when dir is "".
func (c *ShareConfig) SetRoot(dir string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.root = dir
	return c.save()
}

// Allow lets the contact with the given hex public key browse, or stops it.
func (c *ShareConfig) Allow(pubHex string, allow bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if allow {
		c.allowed[pubHex] = true
	} else {
		delete(c.allowed, pubHex)
	}
	return c.save()
}

// Root returns the shared folder ("" if none).
func (c *ShareConfig) Root() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.root
}

// Allowed reports whether the contact may browse.
func (c *ShareConfig) Allowed(pubHex string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.allowed[pubHex]
}

// RootFor returns the folder this contact may browse, or "" if none.
func (c *ShareConfig) RootFor(pubHex string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.allowed[pubHex] {
		return ""
	}
	return c.root
}

func entryOf(name string, fi fs.FileInfo) (wire.Entry, bool) {
	mtime := uint64(max(0, fi.ModTime().Unix())) //nolint:gosec // clamped to ≥ 0
	switch {
	case fi.IsDir():
		return wire.Entry{Name: name, Dir: true, MTime: mtime}, true
	case fi.Mode().IsRegular():
		return wire.Entry{Name: name, Size: uint64(fi.Size()), MTime: mtime}, true //nolint:gosec // sizes are ≥ 0
	}
	return wire.Entry{}, false // symbolic links, devices, sockets and pipes stay hidden
}

// Resolve walks path (already validated by the decoder) from root one component at a time with
// Lstat, never following symbolic links.
func Resolve(root, path string) (wire.Entry, error) {
	fi, err := os.Lstat(root)
	if err != nil || !fi.IsDir() {
		return wire.Entry{}, &ShareFailed{wire.ShareNotShared}
	}
	e, _ := entryOf("", fi)
	cur := root
	if path == "" {
		return e, nil
	}
	for part := range strings.SplitSeq(path, "/") {
		if !e.Dir {
			return wire.Entry{}, &ShareFailed{wire.ShareNotFound}
		}
		cur = filepath.Join(cur, part)
		fi, err := os.Lstat(cur)
		if err != nil {
			return wire.Entry{}, &ShareFailed{wire.ShareNotFound}
		}
		var ok bool
		if e, ok = entryOf(part, fi); !ok {
			return wire.Entry{}, &ShareFailed{wire.ShareNotFound}
		}
	}
	return e, nil
}

// ListDir returns the visible entries of dir in ascending byte order of name. Names a peer could not
// decode (not UTF-8, longer than 255 bytes, or containing a backslash) are left out.
func ListDir(dir string) ([]wire.Entry, error) {
	des, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := make([]wire.Entry, 0, len(des))
	for _, d := range des {
		fi, err := d.Info() // Lstat semantics: links are reported as links
		name := d.Name()
		if err != nil || !utf8.ValidString(name) || len(name) > wire.MaxName || !wire.ValidFileName(name) {
			continue
		}
		if e, ok := entryOf(name, fi); ok {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b wire.Entry) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func page(dir string, offset uint64) (*wire.ShareEntries, error) {
	all, err := ListDir(dir)
	if err != nil {
		return nil, &ShareFailed{wire.ShareNotFound}
	}
	start := min(offset, uint64(len(all)))
	end := min(start+wire.MaxEntries, uint64(len(all)))
	return &wire.ShareEntries{Entries: slices.Clone(all[start:end]), More: end < uint64(len(all))}, nil
}

// ServeShare answers browse requests, starting with first, until the browser closes the stream or
// reads a file. root is "" when this peer may not browse. It returns the offer if a file was sent. It answers
// SHARE_READ with the 0.2.0 offer.
func ServeShare(rw io.ReadWriter, first *wire.Envelope, root string, progress Progress) (*wire.FileOffer, error) {
	return ServeShareWith(rw, first, root, nil, progress)
}

// MediaFor says what the 0.3.0 offer for a file of this name says about it (§5.7).
type MediaFor func(name string) wire.Media

// ServeShareWith is ServeShare that answers SHARE_READ with the 0.3.0 offer when media is set, for a stream on
// /beluga/filex/0.3.0 (§5.7).
func ServeShareWith(rw io.ReadWriter, first *wire.Envelope, root string, media MediaFor, progress Progress) (*wire.FileOffer, error) {
	env := first
	for {
		req, err := wire.ParseBody(env)
		if err != nil {
			return nil, err
		}
		reply, offer, err := answer(rw, req, root, media, progress)
		if offer != nil || err != nil {
			return offer, err
		}
		if err := send(rw, reply); err != nil {
			return nil, err
		}
		step(rw)
		if env, err = wire.ReadMessage(rw); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return nil, nil // the browser is done
			}
			return nil, err
		}
	}
}

// answer handles one request. A file read returns the offer (the transfer already ran); anything else
// returns the reply to send, which is a SHARE_ERROR when the request failed.
func answer(rw io.ReadWriter, req wire.Body, root string, media MediaFor, progress Progress) (wire.Body, *wire.FileOffer, error) {
	fail := func(err error) (wire.Body, *wire.FileOffer, error) {
		if sf, ok := errors.AsType[*ShareFailed](err); ok {
			return &wire.ShareError{Code: sf.Code}, nil, nil
		}
		return nil, nil, err
	}
	if root == "" {
		return &wire.ShareError{Code: wire.ShareNotShared}, nil, nil
	}
	switch r := req.(type) {
	case *wire.ShareWalk:
		e, err := Resolve(root, r.Path)
		if err != nil {
			return fail(err)
		}
		return &wire.ShareStat{Name: e.Name, Dir: e.Dir, Size: e.Size, MTime: e.MTime}, nil, nil
	case *wire.ShareReaddir:
		e, err := Resolve(root, r.Path)
		if err != nil {
			return fail(err)
		}
		if !e.Dir {
			return &wire.ShareError{Code: wire.ShareNotDir}, nil, nil
		}
		p, err := page(filepath.Join(root, filepath.FromSlash(r.Path)), r.Offset)
		if err != nil {
			return fail(err)
		}
		return p, nil, nil
	case *wire.ShareRead:
		e, err := Resolve(root, r.Path)
		if err != nil {
			return fail(err)
		}
		if e.Dir {
			return &wire.ShareError{Code: wire.ShareIsDir}, nil, nil
		}
		offer, err := sendShared(rw, root, r.Path, e.Name, media, progress)
		if err != nil {
			return fail(err)
		}
		return nil, offer, nil
	}
	return nil, nil, fmt.Errorf("%w: unexpected type %d on a browse stream", ErrProtocol, req.Type())
}

// sendShared opens the file through os.Root, which refuses any path that escapes root even if a
// component was swapped for a link after Resolve checked it.
func sendShared(rw io.ReadWriter, root, path, name string, media MediaFor, progress Progress) (*wire.FileOffer, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, &ShareFailed{wire.ShareNotShared}
	}
	defer func() { _ = r.Close() }()
	f, err := r.Open(filepath.FromSlash(path))
	if err != nil {
		return nil, &ShareFailed{wire.ShareNotFound}
	}
	defer func() { _ = f.Close() }()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return nil, &ShareFailed{wire.ShareNotFound}
	}
	var m *wire.Media
	if media != nil {
		mm := media(name)
		m = &mm
	}
	return sendOpen(rw, f, nil, name, m, progress)
}

func ask(rw io.ReadWriter, req wire.Body) (wire.Body, error) {
	step(rw)
	if err := send(rw, req); err != nil {
		return nil, err
	}
	env, err := wire.ReadMessage(rw)
	if err != nil {
		return nil, fmt.Errorf("filex: read reply: %w", err)
	}
	b, err := wire.ParseBody(env)
	if err != nil {
		return nil, err
	}
	if se, ok := b.(*wire.ShareError); ok {
		return nil, &ShareFailed{se.Code}
	}
	return b, nil
}

// StatRemote asks the owner about one path in its shared folder.
func StatRemote(rw io.ReadWriter, path string) (*wire.ShareStat, error) {
	b, err := ask(rw, &wire.ShareWalk{Path: path})
	if err != nil {
		return nil, err
	}
	st, ok := b.(*wire.ShareStat)
	if !ok {
		return nil, fmt.Errorf("%w: expected SHARE_STAT", ErrProtocol)
	}
	return st, nil
}

// ListRemote reads up to 64 entries of a directory in the owner's shared folder.
func ListRemote(rw io.ReadWriter, path string, offset uint64) (*wire.ShareEntries, error) {
	b, err := ask(rw, &wire.ShareReaddir{Path: path, Offset: offset})
	if err != nil {
		return nil, err
	}
	es, ok := b.(*wire.ShareEntries)
	if !ok {
		return nil, fmt.Errorf("%w: expected SHARE_ENTRIES", ErrProtocol)
	}
	return es, nil
}

// GetRemote downloads one file from the owner's shared folder into dest, over /beluga/filex/0.2.0.
func GetRemote(rw io.ReadWriter, path, dest string, maxSize uint64, progress Progress) (string, *wire.FileOffer, error) {
	return GetRemoteOn(rw, false, path, dest, maxSize, progress)
}

// GetRemoteOn is GetRemote on a stream of either version: v3 for /beluga/filex/0.3.0, whose owner answers with the
// 0.3.0 offer (spec §5.7). The other offer ends the transfer.
func GetRemoteOn(rw io.ReadWriter, v3 bool, path, dest string, maxSize uint64, progress Progress) (string, *wire.FileOffer, error) {
	b, err := ask(rw, &wire.ShareRead{Path: path})
	if err != nil {
		return "", nil, err
	}
	var offer *wire.FileOffer
	switch o := b.(type) {
	case *wire.FileOffer:
		if v3 {
			return "", nil, fmt.Errorf("%w: a 0.2.0 offer on a 0.3.0 stream", ErrProtocol)
		}
		offer = o
	case *wire.FileOffer3:
		if !v3 {
			return "", nil, fmt.Errorf("%w: a 0.3.0 offer on a 0.2.0 stream", ErrProtocol)
		}
		offer, _ = o.Split()
	default:
		return "", nil, fmt.Errorf("%w: expected FILE_OFFER", ErrProtocol)
	}
	return ReceiveOffer(rw, offer, dest, maxSize, progress, nil)
}
