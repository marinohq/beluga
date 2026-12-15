package node

import (
	"context"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"

	"github.com/marinohq/beluga/beluga-go/internal/filex"
	"github.com/marinohq/beluga/beluga-go/internal/identity"
	"github.com/marinohq/beluga/beluga-go/internal/p2p"
	"github.com/marinohq/beluga/beluga-go/internal/store"
	"github.com/marinohq/beluga/beluga-go/internal/wire"
)

// Entry is one item in a contact's shared folder (spec/local-api.md).
type Entry struct {
	Name  string `json:"name"`
	Dir   bool   `json:"dir"`
	Size  uint64 `json:"size"`
	MTime uint64 `json:"mtime"`
}

// maxJSONInt is the largest number that every JSON reader gets right.
const maxJSONInt = 1<<53 - 1

// entry bounds the numbers that a contact sent to what an app can read and show.
func entry(name string, dir bool, size, mtime uint64) Entry {
	return Entry{Name: name, Dir: dir, Size: min(size, maxJSONInt), MTime: min(mtime, store.MaxSentAtMS/1000)}
}

// ShareSet shares dir read-only (spec/app-protocol.md §5.4), or stops sharing when dir is nil.
func (n *Node) ShareSet(dir *string) (map[string]any, error) {
	root := ""
	if dir != nil {
		abs, err := filepath.Abs(*dir)
		if err != nil {
			return nil, userErr("not a directory")
		}
		if fi, err := os.Stat(abs); err != nil || !fi.IsDir() {
			return nil, userErr("not a directory")
		}
		root = abs
	}
	if err := n.share.SetRoot(root); err != nil {
		return nil, err
	}
	return map[string]any{"root": nullable(root)}, nil
}

// ShareAllow lets a contact browse the shared folder, or stops it.
func (n *Node) ShareAllow(ref string, allow bool) (map[string]any, error) {
	c, err := n.find(ref)
	if err != nil {
		return nil, err
	}
	if err := n.share.Allow(hex.EncodeToString(c.Pub), allow); err != nil {
		return nil, err
	}
	return map[string]any{"contact": c.Short(), "allowed": allow}, nil
}

// ShareStatus reports the shared folder and the contacts allowed to browse it.
func (n *Node) ShareStatus() map[string]any {
	allowed := []any{}
	for _, c := range n.store.Contacts() {
		if n.share.Allowed(hex.EncodeToString(c.Pub)) {
			allowed = append(allowed, n.View(c))
		}
	}
	return map[string]any{"root": nullable(n.share.Root()), "allowed": allowed}
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func shareErr(err error) error {
	if sf, ok := errors.AsType[*filex.ShareFailed](err); ok {
		return userErr(sf.Error())
	}
	return userErr("browse failed")
}

func (n *Node) browse(ctx context.Context, ref, path string) (stream, string, error) {
	if !wire.ValidSharePath(path) {
		return nil, "", userErr("path must be relative, /-separated, without . or ..")
	}
	c, err := n.find(ref)
	if err != nil {
		return nil, "", err
	}
	s, err := n.open(ctx, c.Pub, c.Hints, p2p.ProtoFilex3, p2p.ProtoFilex)
	return s, c.Short(), err
}

// ShareStat describes one path in a contact's shared folder.
func (n *Node) ShareStat(ctx context.Context, ref, path string) (Entry, error) {
	s, _, err := n.browse(ctx, ref, path)
	if err != nil {
		return Entry{}, err
	}
	defer func() { _ = s.Close() }()
	st, err := filex.StatRemote(s, path)
	if err != nil {
		return Entry{}, shareErr(err)
	}
	return entry(st.Name, st.Dir, st.Size, st.MTime), nil
}

// ShareList lists up to 64 entries of a directory in a contact's shared folder.
func (n *Node) ShareList(ctx context.Context, ref, path string, offset uint64) (map[string]any, error) {
	s, _, err := n.browse(ctx, ref, path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = s.Close() }()
	page, err := filex.ListRemote(s, path, offset)
	if err != nil {
		return nil, shareErr(err)
	}
	entries := make([]Entry, len(page.Entries))
	for i, e := range page.Entries {
		entries[i] = entry(e.Name, e.Dir, e.Size, e.MTime)
	}
	return map[string]any{"entries": entries, "more": page.More}, nil
}

// ShareGet downloads one file from a contact's shared folder into the downloads directory.
func (n *Node) ShareGet(ctx context.Context, ref, path string) (map[string]any, error) {
	s, short, err := n.browse(ctx, ref, path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = s.Close() }()
	if err := os.MkdirAll(n.cfg.Downloads, 0o700); err != nil {
		return nil, err
	}
	tid := randHex(8)
	saved, offer, err := filex.GetRemoteOn(s, s.proto() == p2p.ProtoFilex3, path, n.cfg.Downloads, n.cfg.MaxFileSize, func(done, total uint64) {
		n.events.emit("file.progress", Event{"transfer": tid, "direction": "in", "done": done, "total": total})
	})
	if err != nil && !errors.Is(err, filex.ErrDoneNotSent) { // saved is what counts here
		if _, ok := errors.AsType[*filex.ShareFailed](err); !ok {
			n.events.emit("file.failed", Event{"transfer": tid, "direction": "in"})
		}
		return nil, shareErr(err)
	}
	out := map[string]any{"transfer": tid, "name": offer.Name, "size": offer.Size, "contact": short, "path": saved}
	ev := Event{"direction": "in"}
	for k, v := range out {
		ev[k] = v
	}
	n.events.emit("file.done", ev)
	return out, nil
}

// serveShare answers a browse stream whose first request is env.
func (n *Node) serveShare(s stream, pub []byte, env *wire.Envelope) error {
	tid := randHex(8)
	nid, _ := identity.NodeIDOf(pub) //nolint:errcheck // pub came from a verified peer ID
	var media filex.MediaFor
	if s.proto() == p2p.ProtoFilex3 {
		media = mediaForName // the 0.3.0 offer on a 0.3.0 stream (spec §5.7)
	}
	offer, err := filex.ServeShareWith(s, env, n.share.RootFor(hex.EncodeToString(pub)), media, func(done, total uint64) {
		n.events.emit("file.progress", Event{"transfer": tid, "direction": "out", "done": done, "total": total})
	})
	if err != nil {
		return err
	}
	if offer != nil {
		n.events.emit("file.done", Event{
			"transfer": tid, "direction": "out", "contact": identity.Short(nid), "name": offer.Name, "size": offer.Size,
		})
	}
	return nil
}
