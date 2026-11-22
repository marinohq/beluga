# ADR 0007: Local API first, desktop GUI later

- Status: accepted · 2026-11-18 (local API implemented in P1; the GUI is built only if the schedule leaves room after the landing and docs work)

**Context.** Beluga needs a user interface, but the thesis schedule leaves room for a GUI only in weeks 10–11, and only
if everything else is on time. Whatever UI arrives later must not force a redesign of the node.

**Decision.**
- The node is the only process that holds keys and talks to peers. Every UI is a client of a **local API**:
  JSON-RPC 2.0, newline-delimited, over a unix socket at `<data-dir>/api.sock` with mode `0600`
  ([`spec/local-api.md`](../../spec/local-api.md)). There is no TCP listener, so no tokens or CORS rules are needed.
- Both implementations expose the same methods and events. The `beluga` CLI is the first client, in Go and in Python.
- A desktop GUI, if built, uses **Wails** (Go with the system webview) and the same frontend stack as the website
  (Svelte, brand tokens). It talks to the node through this API or links the node in directly.
- A browser UI served by the node over localhost is allowed for development only, behind a per-launch token, strict
  Host/Origin checks and a strict CSP.

**Why.** One API serves the CLI, the tests and any future UI. Keys never enter a UI process. A unix socket keeps the
attack surface local to the user account. Wails keeps the GUI in Go without adding Rust (Tauri) or a bundled
Chromium (Electron).

**Consequences.** The CLI needs a running node (`belugad` or `beluga run`). Events are push-only over a subscription,
so a slow client loses events instead of slowing the node. Unix sockets limit the data directory path to about
100 bytes. Windows support needs either AF_UNIX (Windows 10+) or named pipes later.
