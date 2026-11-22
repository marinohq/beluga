package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/api"
	"github.com/marinohq/beluga/beluga-go/internal/config"
)

// benchResult is one run of `beluga bench`, printed as a JSON line for testbed/bench.sh. The same shape comes from
// the Python CLI, so the harness treats both implementations alike.
type benchResult struct {
	Impl        string    `json:"impl"`
	Kind        string    `json:"kind"`
	Count       int       `json:"count"`
	Concurrency int       `json:"concurrency"`
	Size        int       `json:"size"`
	SamplesMS   []float64 `json:"samples_ms"`
	WallMS      float64   `json:"wall_ms"`
	Errors      int       `json:"errors"`
}

// runBench times many API calls over long-lived API connections, so the numbers measure the node, not the CLI's
// start-up. Each worker has its own connection (the API answers one connection in order).
func runBench(data string, args []string) error {
	if len(args) == 0 || (args[0] != "chat" && args[0] != "file") {
		return errors.New("usage: beluga bench chat|file CONTACT [--count N] [--concurrency C] [--size BYTES]")
	}
	kind := args[0]
	fs := flag.NewFlagSet("bench", flag.ContinueOnError)
	count := fs.Int("count", 100, "total operations")
	conc := fs.Int("concurrency", 1, "parallel workers, each with its own API connection")
	size := fs.Int("size", 64, "chat text bytes, or file bytes")
	if len(args) < 2 {
		return errors.New("bench: missing CONTACT")
	}
	contact := args[1]
	if err := fs.Parse(args[2:]); err != nil {
		return err
	}
	if *count < 1 || *conc < 1 || *size < 1 {
		return errors.New("bench: count, concurrency and size must be positive")
	}
	paths := make([]string, *conc)
	if kind == "file" {
		dir, err := os.MkdirTemp("", "beluga-bench-")
		if err != nil {
			return err
		}
		defer func() { _ = os.RemoveAll(dir) }()
		for i := range paths {
			paths[i] = filepath.Join(dir, fmt.Sprintf("bench-%d.bin", i))
			buf := make([]byte, *size)
			_, _ = rand.Read(buf)
			if err := os.WriteFile(paths[i], buf, 0o600); err != nil {
				return err
			}
		}
	}
	text := strings.Repeat("b", *size)
	res := benchResult{Impl: "beluga-go", Kind: kind, Count: *count, Concurrency: *conc, Size: *size}
	var mu sync.Mutex
	jobs := make(chan struct{}, *count)
	for range *count {
		jobs <- struct{}{}
	}
	close(jobs)
	var wg sync.WaitGroup
	start := time.Now()
	for w := range *conc {
		c, err := api.Dial(config.SocketPath(data))
		if err != nil {
			return errors.New("no node running for this data directory (start belugad)")
		}
		wg.Go(func() {
			defer func() { _ = c.Close() }()
			for range jobs {
				t0 := time.Now()
				var err error
				if kind == "chat" {
					err = c.Call("chat.send", map[string]any{"contact": contact, "text": text}, nil)
				} else {
					err = c.Call("file.send", map[string]any{"contact": contact, "path": paths[w]}, nil)
				}
				ms := float64(time.Since(t0).Microseconds()) / 1000
				mu.Lock()
				if err != nil {
					res.Errors++
				} else {
					res.SamplesMS = append(res.SamplesMS, ms)
				}
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	res.WallMS = float64(time.Since(start).Microseconds()) / 1000
	return json.NewEncoder(os.Stdout).Encode(res)
}
