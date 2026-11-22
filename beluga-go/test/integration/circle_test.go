//go:build integration

package integration

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/node"
)

// TestCircleSetupWithDHT builds circles of 8 where everyone redeems everyone's invite, with the DHT on. The DHT
// learns non-contacts' addresses from shared contacts and dials them; their connection gate refuses, and libp2p's
// dial backoff used to make the next invite redemption to that peer fail at once (13 of 420 before the fix).
func TestCircleSetupWithDHT(t *testing.T) {
	ctx := context.Background()
	for round := range 3 {
		nodes := make([]*node.Node, 8)
		for i := range nodes {
			n, err := node.New(node.Config{DataDir: t.TempDir(), Listen: loopback, DHT: true})
			if err != nil {
				t.Fatal(err)
			}
			nodes[i] = n
		}
		for i := range nodes {
			for j := i + 1; j < len(nodes); j++ {
				uri, err := nodes[i].CreateInvite(time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := nodes[j].AddContact(ctx, uri, fmt.Sprintf("n%d", i)); err != nil {
					t.Errorf("round %d: n%d redeeming n%d's invite: %v", round, j, i, err)
				}
			}
		}
		for _, n := range nodes {
			_ = n.Close()
		}
	}
}
