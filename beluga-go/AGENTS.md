# AGENTS.md — beluga-go

Go implementation of Beluga on **go-libp2p** (production / migration target). Shares only the app protocol
(`spec/app-protocol.md`) with `beluga-py`. The transport is libp2p (ADR 0004).

## Commands

```sh
make build        # go build -o bin/ ./cmd/...
make test         # go test -race -count=1 ./...   ← -race is mandatory, never drop it
make vet          # go vet ./...
make lint         # golangci-lint v2 (pinned in Makefile)
make vulncheck    # govulncheck, minus the findings accepted (with reasons) in vulncheck.sh
make fmt          # gofmt -s -w .
make integration  # go test -race -tags integration ./test/integration/...
make tailcat      # build the tailcat benchmark baseline (eval only)
go run ./cmd/belugad               # run a node
go test -fuzz=Fuzz ./internal/wire # fuzz decoders
cd desktop && wails3 task build    # desktop app (own module; Wails v3, Svelte 5 + TS, pnpm)
cd desktop/frontend && pnpm test && pnpm run check   # Vitest + svelte-check
bash desktop/frontend/e2e/run.sh   # Playwright: the page alone (e2e/page), then the app (server mode) on a Go node and on a Python node
```

## Stack

Go 1.26 (at least the patch in `go.mod`) · go-libp2p (Noise, QUIC/TCP, yamux, AutoNAT, UPnP/NAT-PMP, DCUtR, Circuit Relay v2) · go-libp2p-kad-dht ·
`fxamacker/cbor` · BLAKE3 · `modernc.org/sqlite` (pure Go, store) · `zalando/go-keyring` · `log/slog` · golangci-lint v2 · distroless container (`deploy/Containerfile`).
go-libp2p is pinned at v0.52.0 (TCP + QUIC, Noise; relay, hole punching and the DHT arrive in P2–P3). BLAKE3 is `lukechampine.com/blake3`, already a libp2p dependency.

## Layout

```
beluga-go/
├── cmd/              # belugad (daemon), beluga (CLI), beluga-tui
├── desktop/          # desktop app: its own Go module (keeps Wails out of the node's go.mod) + frontend/
├── internal/
│   ├── p2p/          # the ONLY place a libp2p host is built
│   ├── discovery/    # invite/ lan/ dht/ rdv/
│   ├── identity/  wire/  chat/  filex/  store/   # app layer, mirrors beluga-py
│   ├── node/  api/  config/  version/
│   ├── client/       # local-API client shared by tui/ and the desktop app (connections, types, start belugad)
│   ├── tui/  desktop/   # terminal app · desktop app logic (no Wails import, tested here)
│   └── bench/tailcat/  # -tags tailcat, eval only
├── test/integration/
└── deploy/
```

## Style (Bad → Correct)

```go
// Bad: routing/contact state mutated from many stream handlers (data race, thesis ref [7])
h.SetStreamHandler(chatID, func(s network.Stream) { contacts[s.Conn().RemotePeer()] = now })
// Correct: mutex declared next to what it guards
type Contacts struct {
	mu   sync.Mutex
	seen map[peer.ID]time.Time // guarded by mu
}
```

```go
// Bad: stream leaked on error, no deadline
s, _ := h.NewStream(ctx, pid, chatID)
// Correct
s, err := h.NewStream(ctx, pid, chatID)
if err != nil { return fmt.Errorf("open chat stream: %w", err) }
defer s.Close()
_ = s.SetDeadline(time.Now().Add(30 * time.Second))
```

```go
// Bad                                   // Correct
go c.readLoop()                          g.Go(func() error { return c.readLoop(ctx) })   // errgroup
nonce := mrand.Uint64()                  _, err := rand.Read(nonce[:])                     // crypto/rand
if bytes.Equal(mac, want) {}             if subtle.ConstantTimeCompare(mac, want) == 1 {}
slog.Info("dial", "addr", ma, "key", k)  slog.Debug("dial", "peer", pid.ShortString())
libp2p.New(libp2p.EnableRelayService())  // relay service only when cfg.VolunteerRelay is true
```

## Guardrails

- App-protocol changes → update `../spec/app-protocol.md` + `../spec/vectors/` + `beluga-py` in the same change.
- **No dedicated infrastructure:** no hardcoded third-party relays or bootstrap servers by default. Relay service is opt-in.
- Only `internal/p2p` imports `libp2p.New`. Other packages get `host.Host` / `network.Stream`.
- `internal/bench/tailcat` keeps `//go:build tailcat`. Never import `tailscale.com` from untagged code.
- No custom crypto (libp2p Noise for transport). No telemetry. Never log keys, plaintext, invites or multiaddrs above `Debug`.
- Unit tests make no internet calls. Use libp2p mocknet or loopback only.
- Ask before adding a module. No `pkg/`.
- **Cross-platform** (Linux, macOS, Windows, Android, FreeBSD): OS-specific code goes in `_unix.go` / `_linux.go` /
  `_windows.go` files behind one function (see `internal/api/listen_*.go`, `internal/client/node_*.go`); paths via
  `filepath`, folders via `internal/config`. CI cross-compiles every target and tests on macOS and Windows.

## References

[`../docs/standards/go.md`](../docs/standards/go.md) · [`../docs/standards/security.md`](../docs/standards/security.md) ·
[`../docs/architecture.md`](../docs/architecture.md) · [`../docs/adr/`](../docs/adr/) · [`../spec/`](../spec/)
