package node

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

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

// noticed is how long a node may take to see that a peer is gone. On macOS a closed connection is not always noticed at once, but by libp2p's keepalive, every 30 s.
func noticed() time.Duration {
	if runtime.GOOS == "darwin" {
		return 45 * time.Second
	}
	return 10 * time.Second
}

// disconnect closes every connection between a and b and waits until both see it.
func disconnect(t *testing.T, a, b *Node) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; {
		_ = a.host.Network().ClosePeer(b.host.ID())
		_ = b.host.Network().ClosePeer(a.host.ID()) // it may not have noticed (see noticed)
		if len(a.host.Network().ConnsToPeer(b.host.ID())) == 0 && len(b.host.Network().ConnsToPeer(a.host.ID())) == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("still connected: %v, the other side %v",
				a.host.Network().ConnsToPeer(b.host.ID()), b.host.Network().ConnsToPeer(a.host.ID()))
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(30 * time.Millisecond) // a HINTS message that had arrived is stored by now
}
