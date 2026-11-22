package node

import (
	"os"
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
