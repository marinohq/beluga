#!/usr/bin/env bash
# Desktop app end-to-end (G1 + G2): two copies of the app (Wails server mode, driven by Playwright in a real
# browser), Alice and Bob, each on its own node. First contact, chat, verify and remove all happen in the UI; so does
# answering a 100 MiB file offer (Bob's node CLI starts the send: the OS file dialog can't be driven here).
#   go: no node runs, so each app starts belugad itself and must stop it on exit.
#   py: a Python node already runs for each data directory; the apps attach and must leave them running.
# Go and Python share the app protocol, not the transport, so each run pairs two nodes of one implementation.
#   bash beluga-go/desktop/frontend/e2e/run.sh [go|py ...]   (default: go py)
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
front=$(dirname "$here"); desk=$(dirname "$front"); gomod=$(dirname "$desk"); repo=$(dirname "$gomod")
impls=("$@"); [[ $# -eq 0 ]] && impls=(go py)
tmp=$(mktemp -d /tmp/bge2e.XXXX) # short: Unix socket paths are limited to ~104 bytes
pids=()
cleanup() { for p in "${pids[@]}"; do kill "$p" 2>/dev/null || true; done; wait 2>/dev/null || true; command rm -rf "$tmp"; }
trap cleanup EXIT
export BELUGA_PASSPHRASE="e2e passphrase, not a secret"

echo "building belugad, beluga, the bindings, the frontend and the app (server mode)…"
(cd "$gomod" && go build -o "$tmp/bin/" ./cmd/belugad ./cmd/beluga)
# server mode needs no GTK/WebKit (cgo off), so this also runs in CI
(cd "$desk" && CGO_ENABLED=0 wails3 generate bindings -f '-tags server' -clean=true -ts >/dev/null)
(cd "$front" && pnpm run build >/dev/null)
(cd "$desk" && CGO_ENABLED=0 go build -tags server -o "$tmp/bin/beluga-desktop-server" .)

nodeflags=(--listen /ip4/127.0.0.1/tcp/0 --lan=false --dht=false --upnp=false)
nodeargs=(); for f in "${nodeflags[@]}"; do nodeargs+=("--node-arg=$f"); done
wait_sock() { for _ in $(seq 100); do [[ -S $1 ]] && return 0; sleep 0.1; done; echo "no socket $1" >&2; return 1; }
cli() { # cli IMPL DIR ARGS…: the node's own CLI
  local impl=$1 dir=$2; shift 2
  if [[ $impl == go ]]; then "$tmp/bin/beluga" --data "$dir" "$@"; else uv run --project "$repo/beluga-py" beluga --data "$dir" "$@"; fi
}
status=0
for impl in "${impls[@]}"; do
  [[ $impl == go || $impl == py ]] || { echo "unknown implementation $impl" >&2; exit 2; }
  echo "== two desktop apps on $impl nodes"
  declare -A url=() pid=()
  for who in alice bob; do
    dir="$tmp/$impl-$who"; mkdir -p "$dir"
    if [[ $impl == py ]]; then
      (cd "$repo/beluga-py" && exec uv run beluga --data "$dir" run --listen 127.0.0.1:0 --no-lan) 2>"$dir.node.log" & pids+=($!)
      wait_sock "$dir/api.sock"
    fi
    port=$((34200 + RANDOM % 700))
    WAILS_SERVER_PORT=$port "$tmp/bin/beluga-desktop-server" --data "$dir" --belugad "$tmp/bin/belugad" \
      "${nodeargs[@]}" 2>"$dir.app.log" & pid[$who]=$!; pids+=("${pid[$who]}")
    url[$who]="http://localhost:$port"
  done
  for who in alice bob; do
    for _ in $(seq 100); do curl -fs "${url[$who]}/" >/dev/null && break; sleep 0.2; done
  done
  if [[ $impl == go ]]; then bobcli=$(printf '["%s","--data","%s"]' "$tmp/bin/beluga" "$tmp/$impl-bob")
  else bobcli=$(printf '["uv","run","--project","%s","beluga","--data","%s"]' "$repo/beluga-py" "$tmp/$impl-bob"); fi
  if ALICE_URL=${url[alice]} BOB_URL=${url[bob]} ALICE_DATA="$tmp/$impl-alice" BOB_CLI="$bobcli" \
    bash -c "cd '$front' && pnpm exec playwright test"; then r=ok; else r=FAILED; status=1; fi
  for who in alice bob; do
    kill -TERM "${pid[$who]}"; wait "${pid[$who]}" 2>/dev/null || true
    alive=no; cli "$impl" "$tmp/$impl-$who" info >/dev/null 2>&1 && alive=yes
    case $impl/$alive in
      go/yes) echo "   $who: the belugad the app started still runs after it quit" >&2; r="$r, child left running"; status=1 ;;
      py/no) echo "   $who: the app stopped a node it only attached to" >&2; r="$r, attached node stopped"; status=1 ;;
    esac
  done
  echo "   $impl: $r"
done
exit $status
