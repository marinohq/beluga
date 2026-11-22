//go:build tailcat

package main

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/signal"
	"time"

	"github.com/tailscale/tailcat"
	"tailscale.com/tailcfg"
)

const benchPort = 9

type result struct {
	Impl        string    `json:"impl"`
	Kind        string    `json:"kind"`
	Count       int       `json:"count"`
	Concurrency int       `json:"concurrency"`
	Size        int       `json:"size"`
	SamplesMS   []float64 `json:"samples_ms"`
	WallMS      float64   `json:"wall_ms"`
	Errors      int       `json:"errors"`
	// path results only
	SetupMS    float64 `json:"setup_ms,omitempty"`
	Direct     bool    `json:"direct"`
	ToDirectMS float64 `json:"to_direct_ms,omitempty"`
}

func main() {
	if len(os.Args) < 2 {
		log.Fatal("usage: tcbench serve|client [flags]")
	}
	var err error
	switch os.Args[1] {
	case "serve":
		err = serve(os.Args[2:])
	case "client":
		err = client(os.Args[2:])
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		log.Fatal(err)
	}
}

func quiet(string, ...any) {}

func serve(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	host := fs.String("derp-host", "derp", "DERP hostname (TLS is not verified: testbed only)")
	ip := fs.String("derp-ip", "", "DERP IPv4 address")
	port := fs.Int("derp-port", 443, "DERP TLS port")
	stun := fs.Int("stun-port", 3478, "DERP STUN port")
	_ = fs.Parse(args)
	if *ip == "" {
		return errors.New("--derp-ip is required")
	}
	s := &tailcat.Server{
		Logf: quiet,
		Region: &tailcfg.DERPRegion{
			RegionID: 900, RegionCode: "beluga", RegionName: "testbed",
			Nodes: []*tailcfg.DERPNode{{
				Name: "900a", RegionID: 900, HostName: *host, IPv4: *ip,
				DERPPort: *port, STUNPort: *stun, InsecureForTests: true,
			}},
		},
		OnTCP: func(p uint16) func(net.Conn) {
			if p != benchPort {
				return nil
			}
			return handle
		},
	}
	if err := s.Start(); err != nil {
		return err
	}
	defer func() { _ = s.Close() }()
	fmt.Println(s.TailcatAddr())
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	<-ctx.Done()
	return nil
}

// handle serves one connection: 'e' echoes 64-byte messages, 's' sinks a length-prefixed blob and answers "ok".
func handle(c net.Conn) {
	defer func() { _ = c.Close() }()
	var mode [1]byte
	if _, err := io.ReadFull(c, mode[:]); err != nil {
		return
	}
	switch mode[0] {
	case 'e':
		buf := make([]byte, 64)
		for {
			if _, err := io.ReadFull(c, buf); err != nil {
				return
			}
			if _, err := c.Write(buf); err != nil {
				return
			}
		}
	case 's':
		var n [8]byte
		for {
			if _, err := io.ReadFull(c, n[:]); err != nil {
				return
			}
			if _, err := io.CopyN(io.Discard, c, int64(binary.BigEndian.Uint64(n[:]))); err != nil { //nolint:gosec // testbed sizes
				return
			}
			if _, err := c.Write([]byte("ok")); err != nil {
				return
			}
		}
	}
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

func client(args []string) error {
	fs := flag.NewFlagSet("client", flag.ExitOnError)
	addr := fs.String("addr", "", "tailcat address printed by `tcbench serve`")
	count := fs.Int("count", 200, "echo round trips")
	size := fs.Int("size", 16<<20, "bytes per sink transfer")
	transfers := fs.Int("transfers", 5, "sink transfers")
	directWait := fs.Duration("direct-wait", 15*time.Second, "how long to wait for a direct path")
	_ = fs.Parse(args)
	if *addr == "" {
		return errors.New("--addr is required")
	}
	ctx := context.Background()
	c := tailcat.NewClient(tailcat.Addr(*addr))
	c.Logf = quiet
	defer func() { _ = c.Close() }()
	enc := json.NewEncoder(os.Stdout)

	// Path: time to the first working connection (DERP bootstrap), then disco pings until the path turns direct.
	t0 := time.Now()
	conn, err := c.DialTCPPort(ctx, benchPort)
	if err != nil {
		return err
	}
	if _, err := conn.Write([]byte{'e'}); err != nil {
		return err
	}
	ping := make([]byte, 64)
	_, _ = rand.Read(ping)
	if err := roundTrip(conn, ping); err != nil {
		return err
	}
	path := result{Impl: "tailcat", Kind: "path", Count: 1, Concurrency: 1, SetupMS: ms(time.Since(t0)), SamplesMS: []float64{}}
	t1 := time.Now()
	for time.Since(t1) < *directWait {
		pr, err := c.DiscoPing(ctx)
		if err == nil && pr.Endpoint != "" {
			path.Direct, path.ToDirectMS = true, ms(time.Since(t1))
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if err := enc.Encode(path); err != nil {
		return err
	}

	// Latency: 64-byte echoes on the open connection (the counterpart of `beluga bench chat`).
	rtt := result{Impl: "tailcat", Kind: "chat", Count: *count, Concurrency: 1, Size: 64}
	start := time.Now()
	for range *count {
		t := time.Now()
		if err := roundTrip(conn, ping); err != nil {
			rtt.Errors++
			continue
		}
		rtt.SamplesMS = append(rtt.SamplesMS, ms(time.Since(t)))
	}
	rtt.WallMS = ms(time.Since(start))
	_ = conn.Close()
	if err := enc.Encode(rtt); err != nil {
		return err
	}

	// Throughput: length-prefixed blobs (the counterpart of `beluga bench file`, without hashing or chunk requests).
	sc, err := c.DialTCPPort(ctx, benchPort)
	if err != nil {
		return err
	}
	defer func() { _ = sc.Close() }()
	if _, err := sc.Write([]byte{'s'}); err != nil {
		return err
	}
	blob := make([]byte, *size)
	_, _ = rand.Read(blob)
	tp := result{Impl: "tailcat", Kind: "file", Count: *transfers, Concurrency: 1, Size: *size}
	start = time.Now()
	for range *transfers {
		t := time.Now()
		var n [8]byte
		binary.BigEndian.PutUint64(n[:], uint64(*size)) //nolint:gosec // positive flag value
		ok := make([]byte, 2)
		if _, err := sc.Write(append(n[:], blob...)); err != nil {
			tp.Errors++
			continue
		}
		if _, err := io.ReadFull(sc, ok); err != nil || string(ok) != "ok" {
			tp.Errors++
			continue
		}
		tp.SamplesMS = append(tp.SamplesMS, ms(time.Since(t)))
	}
	tp.WallMS = ms(time.Since(start))
	return enc.Encode(tp)
}

func roundTrip(c net.Conn, msg []byte) error {
	if _, err := c.Write(msg); err != nil {
		return err
	}
	back := make([]byte, len(msg))
	_, err := io.ReadFull(c, back)
	return err
}
