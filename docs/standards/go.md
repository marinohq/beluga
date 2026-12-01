# Go Standards (`beluga-go`)

- Go 1.26, at least the patch release in `go.mod` (security fixes; `make vulncheck`). Standard library first. Each new dependency needs a one-line justification in the PR/commit.
- Layout: `cmd/` for binaries, `internal/` for everything else. No `pkg/` until an external consumer exists.
- Every goroutine has an owner, a `context.Context`, and an exit path. Use `errgroup` for groups.
- Shared state is owned by one goroutine (channels), or protected by a mutex declared next to the fields it guards.
- Wrap errors with `fmt.Errorf("op: %w", err)`. Sentinel errors are `var ErrX = errors.New(...)`.
- Logging: `log/slog`, structured, with secrets redacted.
- go-libp2p: build the host only in `internal/p2p`. Other packages receive `host.Host` / streams, never construct one.
  Pin libp2p versions and close every `network.Stream` (`defer s.Close()`, `s.Reset()` on error).
- Tests: table-driven, `t.Parallel()` where safe, `-race` always. Fuzz decoders (`go test -fuzz`).
- Accept interfaces, return structs. Keep interfaces small and define them where they are consumed.
