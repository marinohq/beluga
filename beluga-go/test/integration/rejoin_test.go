//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/node"
	"github.com/marinohq/beluga/beluga-go/internal/store"
)

// TestRejoinAfterMove measures, for Chapter 4, how long a circle of contacts takes to reach a member again after it
// moved to a new port while nobody was talking to it: with the private DHT (its seeding dials and blinded records)
// and without it. LAN discovery is off, so neither beacons nor a chat from the mover can help. Loopback only: it
// measures whether and how soon, not network latency. Opt-in:
//
//	BELUGA_MEASURE=1 go test -tags integration -timeout 40m -run RejoinAfterMove -v ./test/integration/
func TestRejoinAfterMove(t *testing.T) {
	if os.Getenv("BELUGA_MEASURE") == "" {
		t.Skip("set BELUGA_MEASURE=1 to run the rejoin measurement")
	}
	const reps = 3
	for _, dht := range []bool{false, true} {
		for _, size := range []int{2, 3, 5, 8} {
			for rep := 1; rep <= reps; rep++ {
				r := rejoin(t, size, dht)
				line, _ := json.Marshal(map[string]any{
					"kind": "rejoin", "dht": dht, "circle": size, "rep": rep, "reached": r.reached, "ms": r.ms,
					"setup_retries": r.retries, "setup_failed": r.setupFailed,
				})
				fmt.Println(string(line)) // one JSON line per run, like testbed/bench.sh
			}
		}
	}
}

type rejoinRun struct {
	ms          int64
	reached     bool
	retries     int  // invite redemptions retried while building the circle
	setupFailed bool // a redemption still failed after setupTries: the run measured nothing
}

// setupTries bounds each invite redemption while building the circle. Setup is not what this measures, so a
// transient loopback dial failure is retried (and counted) instead of ending the whole measurement.
const setupTries = 3

// rejoin builds a circle where everyone is everyone's contact, moves the last member to a new port, and has the
// first one send to it until it is delivered, or 60 s pass (20 s without the DHT: nothing there can find it).
func rejoin(t *testing.T, size int, dht bool) rejoinRun {
	t.Helper()
	ctx := context.Background()
	cfg := func(dir string) node.Config { return node.Config{DataDir: dir, Listen: loopback, DHT: dht} }
	dirs := make([]string, size)
	nodes := make([]*node.Node, size)
	var run rejoinRun
	for i := range nodes {
		dirs[i] = t.TempDir()
		n, err := node.New(cfg(dirs[i]))
		if err != nil {
			t.Fatal(err)
		}
		nodes[i] = n
	}
	defer func() {
		for _, n := range nodes {
			_ = n.Close()
		}
	}()
	for i := range nodes {
		for j := i + 1; j < size; j++ {
			var err2 error
			for try := 1; try <= setupTries; try++ {
				uri, err := nodes[i].CreateInvite(time.Hour) // fresh each try: a failed one may be used up
				if err != nil {
					t.Fatal(err)
				}
				if _, err2 = nodes[j].AddContact(ctx, uri, fmt.Sprintf("n%d", i)); err2 == nil {
					break
				}
				if try < setupTries {
					run.retries++
					time.Sleep(time.Second)
				}
			}
			if err2 != nil {
				t.Logf("circle %d: redeem n%d by n%d failed %d times: %v", size, i, j, setupTries, err2)
				run.setupFailed, run.ms = true, -1
				return run
			}
		}
	}
	last := size - 1
	target := nodes[last].Info()["short"].(string)
	_ = nodes[last].Close()
	moved, err := node.New(cfg(dirs[last])) // port 0: a new port
	if err != nil {
		t.Fatal(err)
	}
	nodes[last] = moved
	t0 := time.Now()
	wait := 60 * time.Second
	if !dht {
		wait = 20 * time.Second
	}
	deadline := t0.Add(wait)
	for time.Now().Before(deadline) {
		m, err := nodes[0].SendChat(ctx, target, "where are you?")
		if err == nil && m.State == store.StateDelivered {
			run.ms, run.reached = time.Since(t0).Milliseconds(), true
			return run
		}
		time.Sleep(500 * time.Millisecond)
	}
	run.ms = -1
	return run
}
