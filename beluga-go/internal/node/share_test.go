package node

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/marinohq/beluga/beluga-go/internal/identity"
)

// sharedPair: A shares a folder with a file, a subfolder and two links out of it; B is A's contact ("alice").
func sharedPair(t *testing.T) (a, b *Node, root string) {
	t.Helper()
	a, b = newNode(t), newNode(t)
	befriend(t, a, b)
	tmp := t.TempDir()
	root = filepath.Join(tmp, "share")
	must(t, os.MkdirAll(filepath.Join(root, "photos"), 0o700))
	must(t, os.WriteFile(filepath.Join(root, "notes.txt"), bytes.Repeat([]byte("belu "), 1000), 0o600))
	img := make([]byte, 70_000)
	_, _ = rand.Read(img)
	must(t, os.WriteFile(filepath.Join(root, "photos", "reef.png"), img, 0o600))
	secret := filepath.Join(tmp, "secret.txt")
	must(t, os.WriteFile(secret, []byte("outside the share"), 0o600))
	must(t, os.Symlink(secret, filepath.Join(root, "escape")))
	must(t, os.Symlink(tmp, filepath.Join(root, "escape-dir")))
	if _, err := a.ShareSet(&root); err != nil {
		t.Fatal(err)
	}
	return a, b, root
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func allow(t *testing.T, a, b *Node, on bool) {
	t.Helper()
	if _, err := a.ShareAllow(identity.Short(b.id.NodeID()), on); err != nil {
		t.Fatal(err)
	}
}

func TestShareOffUntilAllowed(t *testing.T) {
	t.Parallel()
	a, b, _ := sharedPair(t)
	ctx := context.Background()
	if _, err := b.ShareList(ctx, "alice", "", 0); err == nil || !strings.Contains(err.Error(), "nothing shared") {
		t.Fatalf("err = %v, want nothing shared", err)
	}
	allow(t, a, b, true)
	if _, err := b.ShareList(ctx, "alice", "", 0); err != nil {
		t.Fatal(err)
	}
	allow(t, a, b, false)
	if _, err := b.ShareStat(ctx, "alice", "notes.txt"); err == nil {
		t.Fatal("browsed after deny")
	}
}

func TestShareBrowseAndGet(t *testing.T) {
	t.Parallel()
	a, b, root := sharedPair(t)
	allow(t, a, b, true)
	ctx := context.Background()
	page, err := b.ShareList(ctx, "alice", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	es, _ := page["entries"].([]Entry)
	if len(es) != 2 || es[0].Name != "notes.txt" || es[1].Name != "photos" || !es[1].Dir || page["more"] != false {
		t.Fatalf("listing = %+v", page) // links hidden, sorted by name
	}
	st, err := b.ShareStat(ctx, "alice", "photos/reef.png")
	if err != nil || st.Size != 70_000 || st.Dir || st.Name != "reef.png" {
		t.Fatalf("stat = %+v, %v", st, err)
	}
	got, err := b.ShareGet(ctx, "alice", "photos/reef.png")
	if err != nil {
		t.Fatal(err)
	}
	have, _ := os.ReadFile(got["path"].(string))                      //nolint:gosec // path returned by the node under test
	want, _ := os.ReadFile(filepath.Join(root, "photos", "reef.png")) //nolint:gosec // test fixture
	if !bytes.Equal(have, want) {
		t.Fatal("downloaded file differs")
	}
}

func TestShareErrors(t *testing.T) {
	t.Parallel()
	a, b, _ := sharedPair(t)
	allow(t, a, b, true)
	ctx := context.Background()
	for _, c := range []struct{ op, path, want string }{
		{"list", "notes.txt", "not a directory"},
		{"get", "photos", "is a directory"},
		{"stat", "missing", "not found"},
		{"stat", "escape", "not found"},
		{"list", "escape-dir", "not found"},
		{"get", "escape-dir/secret.txt", "not found"},
		{"stat", "notes.txt/x", "not found"},
		{"stat", "/etc", "relative"},
		{"stat", "../x", "relative"},
		{"stat", "a//b", "relative"},
	} {
		var err error
		switch c.op {
		case "list":
			_, err = b.ShareList(ctx, "alice", c.path, 0)
		case "get":
			_, err = b.ShareGet(ctx, "alice", c.path)
		default:
			_, err = b.ShareStat(ctx, "alice", c.path)
		}
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %q: err = %v, want %q", c.op, c.path, err, c.want)
		}
	}
}

func TestSharePaging(t *testing.T) {
	t.Parallel()
	a, b, root := sharedPair(t)
	allow(t, a, b, true)
	many := filepath.Join(root, "many")
	must(t, os.Mkdir(many, 0o700))
	for i := range 70 {
		must(t, os.WriteFile(filepath.Join(many, fmt.Sprintf("f%03d", i)), nil, 0o600))
	}
	ctx := context.Background()
	first, err := b.ShareList(ctx, "alice", "many", 0)
	must(t, err)
	second, err := b.ShareList(ctx, "alice", "many", 64)
	must(t, err)
	e1, _ := first["entries"].([]Entry)
	e2, _ := second["entries"].([]Entry)
	if len(e1) != 64 || first["more"] != true || len(e2) != 6 || second["more"] != false {
		t.Fatalf("pages: %d more=%v, %d more=%v", len(e1), first["more"], len(e2), second["more"])
	}
	if e1[0].Name != "f000" || e2[5].Name != "f069" {
		t.Fatal("pages out of order")
	}
}

func TestShareSettingsPersist(t *testing.T) {
	t.Parallel()
	a, b, root := sharedPair(t)
	allow(t, a, b, true)
	fi, err := os.Stat(filepath.Join(a.cfg.DataDir, "share.json"))
	if err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600) {
		t.Fatalf("share.json: %v %v", fi, err)
	}
	st := a.ShareStatus()
	if st["root"] != root {
		t.Fatalf("root = %v", st["root"])
	}
	if l, _ := st["allowed"].([]any); len(l) != 1 {
		t.Fatalf("allowed = %v", st["allowed"])
	}
	if _, err := a.ShareSet(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := b.ShareList(context.Background(), "alice", "", 0); err == nil {
		t.Fatal("browsed after sharing stopped")
	}
}
