#!/usr/bin/env bash
# Known vulnerabilities in code the node calls (govulncheck), minus the ones accepted below. `make vulncheck`; CI runs it.
# A finding that isn't listed fails the check, and so does a listed one that is gone: remove its line then.
set -eu
cd "$(dirname "$0")"

# Accepted, with the reason (2026-11-29). Each one goes away with a module update, which is its own change.
#   GO-2024-3218 kad-dht: no fixed version. Content censorship of a public DHT; Beluga's DHT is private, contacts only.
#   GO-2026-6278 gorilla/websocket: through go-libp2p; the WebSocket transport is not enabled.
#   GO-2026-6974 otel/trace: through go-libp2p-kad-dht; no exporter is configured.
accepted="GO-2024-3218
GO-2026-6278
GO-2026-6974"

out=$(mktemp)
trap 'rm -f "$out"' EXIT
# Exit code 0 in JSON mode whatever it finds; anything else is a failed scan. A finding whose trace starts with a
# function is called, the others are only imported or required.
go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 -format json ./... >"$out"
found=$(jq -r 'select(.finding != null) | .finding | select(.trace[0].function != null) | .osv' "$out" | sort -u)

new=$(printf '%s\n' "$found" | grep -vxF "$accepted" | grep . || true)
gone=$(printf '%s\n' "$accepted" | grep -vxF "${found:-none}" || true)
printf 'called: %s, accepted: %s\n' "$(printf '%s\n' "$found" | grep -c . || true)" "$(printf '%s\n' "$accepted" | grep -c .)"
if [ -n "$new" ]; then
  printf 'not accepted (https://pkg.go.dev/vuln/ID):\n%s\n' "$new" >&2
  exit 1
fi
if [ -n "$gone" ]; then
  printf 'accepted but gone, remove from vulncheck.sh:\n%s\n' "$gone" >&2
  exit 1
fi
