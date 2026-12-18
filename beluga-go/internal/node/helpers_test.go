package node

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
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

// patience is the longest a test waits for something that should happen: a delivery, an event, a state. It is a
// ceiling, not a delay: a test that works goes on the moment the thing happens, so only a broken one waits this long.
// Generous on purpose: CI machines are shared and slow at times (macOS disks, Windows timers), and a tight ceiling
// there fails tests whose code is right.
const patience = time.Minute

// noticed is how long a node may take to see that a peer is gone. On macOS a closed connection is not always noticed
// at once, but by libp2p's keepalive, every 30 s; patience covers that too.
func noticed() time.Duration { return patience }

// disconnect closes every connection between a and b and waits until both see it.
func disconnect(t *testing.T, a, b *Node) {
	t.Helper()
	for deadline := time.Now().Add(patience); ; {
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

// waitDelivered waits until m, sent by n, is delivered. A send that takes longer than its own timeout (a slow disk, a
// loaded machine) returns pending and the outbox goes on: right behaviour, so tests wait for the outcome.
func waitDelivered(t *testing.T, n *Node, m Message) {
	t.Helper()
	for deadline := time.Now().Add(patience); ; time.Sleep(20 * time.Millisecond) {
		got, err := n.store.GetMessage(context.Background(), m.Contact, m.ID)
		if err == nil && (got.State == store.StateDelivered || got.State == stateRead) { // read is past delivered
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("not delivered after %v: %v %v", patience, got.State, err)
		}
	}
}
