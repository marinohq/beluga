package node

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/marinohq/beluga/beluga-go/internal/identity"
	"github.com/marinohq/beluga/beluga-go/internal/store"
)

func storeContact(pub []byte, hints []string) store.Contact {
	return store.Contact{Pub: pub, Name: "", Hints: hints}
}

func identityShort(n *Node) string { return identity.Short(n.id.NodeID()) }

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // test temp file
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// execSQL changes n's database behind its back, to make the store fail where a test wants it to.
func execSQL(t *testing.T, n *Node, q string) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(n.cfg.DataDir, store.DBFile)+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(context.Background(), q); err != nil {
		t.Fatal(err)
	}
}
