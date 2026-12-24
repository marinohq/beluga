#!/usr/bin/env bash
# Desktop app end-to-end (G1-G4): two copies of the app (Wails server mode, driven by Playwright in a real browser),
# Alice and Bob, each on its own node. The welcome screens, first contact, chat, rename, settings, verify and remove
# all happen in the UI; so does answering
# a 100 MiB file offer (Bob's node CLI starts the send: the OS file dialog can't be driven here).
#   go: no node runs, so each app starts the node in its own binary and must stop it on exit.
#   py: a Python node already runs for each data directory; the apps attach and must leave them running.
# Go and Python share the app protocol, not the transport, so each run pairs two nodes of one implementation.
#   page: no app and no node: the page on made-up data (e2e/page), for how it looks and where the keyboard goes.
#   lock: a Go node with a passphrase that the app doesn't have, and the way back in (e2e/lock.spec.ts).
#   history, history-py: unread counts across reloads and more than one page of messages, on real nodes.
#   keyring: a Go node whose key is in a system keyring that is locked at first. Needs dbus-run-session and
#     gnome-keyring-daemon, run here on a bus and in a home of their own: never the user's.
#   [E2E_JUNIT_DIR=dir] beluga-go/desktop/frontend/e2e/run.sh [page|go|py|lock|history|history-py|keyring ...]
#     (default: all but keyring)
# POSIX sh code run by bash; CI checks it with shellcheck --shell=sh.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
front=$(dirname "$here"); desk=$(dirname "$front"); gomod=$(dirname "$desk"); repo=$(dirname "$gomod")
[ $# -gt 0 ] || set -- page go py lock history history-py
# The keyring run needs a bus of its own: this script again, inside it.
if [ "$1" = keyring ] && [ $# -eq 1 ] && [ "${E2E_BUS:-}" != own ]; then
  for c in dbus-run-session gnome-keyring-daemon; do
    command -v "$c" >/dev/null || { echo "the keyring run needs $c" >&2; exit 2; }
  done
  # It starts no services by itself: only what is started here answers on it.
  bus_=$(mktemp -d "${E2E_TMP:-/tmp}/bgbus.XXXX")
  cat >"$bus_/bus.conf" <<EOF
<busconfig><type>session</type><listen>unix:dir=$bus_</listen><policy context="default"><allow send_destination="*" eavesdrop="true"/><allow eavesdrop="true"/><allow own="*"/></policy></busconfig>
EOF
  r_=0; E2E_BUS=own dbus-run-session --config-file="$bus_/bus.conf" -- "$0" keyring || r_=$?
  command rm -rf "$bus_"
  exit "$r_"
fi
# Short: Unix socket paths are limited to ~104 bytes. It needs about 1 GB; E2E_TMP names another place than /tmp.
tmp=$(mktemp -d "${E2E_TMP:-/tmp}/bge2e.XXXX")
pids=""
# shellcheck disable=SC2329 # called by the trap below
cleanup() {
  for p in $pids; do kill "$p" 2>/dev/null || true; done
  wait 2>/dev/null || true
  command rm -rf "$tmp"
}
trap cleanup EXIT
export BELUGA_PASSPHRASE="e2e passphrase, not a secret"
mkdir "$tmp/t"
export TMPDIR="$tmp/t" # the 100 MiB test files go with the rest (/tmp may be in memory)
export BELUGA_KEYRING=off # never touch the keyring of whoever runs this
# Nor their desktop: no session bus, so the apps here show no notifications on it.
[ "${E2E_BUS:-}" = own ] || export DBUS_SESSION_BUS_ADDRESS="unix:path=$tmp/no-bus"

echo "building belugad, beluga, the bindings, the frontend and the app (server mode)…"
(cd "$gomod" && go build -o "$tmp/bin/" ./cmd/belugad ./cmd/beluga)
# server mode needs no GTK/WebKit (cgo off), so this also runs in CI
(cd "$desk" && CGO_ENABLED=0 wails3 generate bindings -f '-tags server' -clean=true -ts >/dev/null)
(cd "$front" && pnpm run build >/dev/null)
(cd "$desk" && CGO_ENABLED=0 go build -tags server -o "$tmp/bin/beluga-desktop-server" .)

# retry N CMD...: run CMD up to N times, 0.2 s apart, until it succeeds.
retry() {
  n=$1; shift
  while [ "$n" -gt 0 ]; do
    if "$@"; then return 0; fi
    n=$((n - 1)); sleep 0.2
  done
  return 1
}
# cli IMPL DIR ARGS...: the node's own CLI.
cli() {
  impl_=$1 dir_=$2; shift 2
  if [ "$impl_" = go ]; then "$tmp/bin/beluga" --data "$dir_" "$@"
  else uv run --project "$repo/beluga-py" beluga --data "$dir_" "$@"; fi
}
# A free-enough port: 34200-34899, from /dev/urandom ($RANDOM is not POSIX).
pick_port() { echo $((34200 + $(od -An -N2 -tu2 /dev/urandom | tr -d ' ') % 700)); }
# start_app IMPL WHO: start WHO's node (Python only; the Go app starts its own) and app; sets app_pid and app_url.
start_app() {
  dir_="$tmp/$1-$2"; mkdir -p "$dir_"
  if [ "$1" = py ]; then
    (cd "$repo/beluga-py" && exec uv run beluga --data "$dir_" run --listen 127.0.0.1:0 --no-lan) 2>"$dir_.node.log" &
    pids="$pids $!"
    retry 50 test -S "$dir_/api.sock" || { echo "no socket in $dir_" >&2; return 1; }
  fi
  # The ports are in Linux's ephemeral range, so one may be taken by an outgoing connection: then the app exits,
  # and it is started again on another port.
  tries_=3
  while :; do
    port=$(pick_port)
    WAILS_SERVER_PORT=$port "$tmp/bin/beluga-desktop-server" --data "$dir_" \
      --settings "$dir_.desktop.toml" \
      --node-arg=--listen --node-arg=/ip4/127.0.0.1/tcp/0 --node-arg=--lan=false --node-arg=--dht=false \
      --node-arg=--upnp=false 2>>"$dir_.app.log" &
    app_pid=$!; pids="$pids $app_pid"
    app_url="http://localhost:$port"
    up_=0; wait_app "$app_pid" "$app_url" || up_=$?
    [ "$up_" -eq 0 ] && return 0
    tries_=$((tries_ - 1))
    if [ "$up_" -eq 1 ] || [ "$tries_" -eq 0 ]; then break; fi
    echo "   the app for $2 exited (port $port taken?), trying another port" >&2
  done
  echo "the app for $2 didn't start; its log:" >&2
  tail -n 30 "$dir_.app.log" >&2
  return 1
}
# wait_app PID URL: 0 once the app answers, 2 as soon as it has exited, 1 if it runs but doesn't answer in 20 s.
wait_app() {
  n_=100
  while [ "$n_" -gt 0 ]; do
    if curl -fs "$2/" >/dev/null; then return 0; fi
    kill -0 "$1" 2>/dev/null || return 2
    n_=$((n_ - 1)); sleep 0.2
  done
  return 1
}
# stop_app IMPL WHO PID: quit the app and check what happened to its node.
stop_app() {
  kill -TERM "$3"; wait "$3" 2>/dev/null || true
  alive=no
  if cli "$1" "$tmp/$1-$2" info >/dev/null 2>&1; then alive=yes; fi
  case $1/$alive in
    go/yes) echo "   $2: the belugad the app started still runs after it quit" >&2; return 1 ;;
    py/no) echo "   $2: the app stopped a node it only attached to" >&2; return 1 ;;
  esac
}

status=0
for impl in "$@"; do
  export E2E_RUN="$impl" # a failed test's trace: test-results/<run>/, open it with `pnpm exec playwright show-trace`
  # E2E_JUNIT_DIR set (make e2e JUNIT=dir, CI): Playwright's JUnit results of this run go to e2e-<run>.xml there.
  if [ -n "${E2E_JUNIT_DIR:-}" ]; then mkdir -p "$E2E_JUNIT_DIR"; export PLAYWRIGHT_JUNIT_OUTPUT_FILE="$E2E_JUNIT_DIR/e2e-$impl.xml"; fi
  if [ "$impl" = page ]; then
    echo "== the page alone"
    if (cd "$front" && PAGE_PORT=$(pick_port) pnpm exec playwright test --config playwright.page.config.ts); then r=ok; else
      r=FAILED; status=1
      # Where the page was when a test failed: the next runs clear test-results, and CI keeps only the log.
      find "$front/test-results/page" -name error-context.md -exec sh -c 'for f; do echo "--- $f"; head -c 20000 "$f"; done' sh {} + 2>/dev/null || :
    fi
    echo "   page: $r"
    continue
  fi
  if [ "$impl" = lock ]; then
    echo "== a locked Go node"
    # Make the encrypted identity first, then start the app without the passphrase.
    mkdir -p "$tmp/go-locked"
    "$tmp/bin/belugad" --data "$tmp/go-locked" --listen /ip4/127.0.0.1/tcp/0 --lan=false --dht=false --upnp=false 2>"$tmp/lock.node.log" &
    lock_pid=$!; pids="$pids $lock_pid"
    if retry 50 test -S "$tmp/go-locked/api.sock" && cli go "$tmp/go-locked" info >/dev/null; then
      kill -TERM "$lock_pid"; wait "$lock_pid" 2>/dev/null || true
      pass_=$BELUGA_PASSPHRASE; unset BELUGA_PASSPHRASE
      start_app go locked; app_=$app_pid
      export BELUGA_PASSPHRASE="$pass_"
      if (cd "$front" && E2E_SPEC=lock.spec.ts PASS=$pass_ ALICE_URL=$app_url pnpm exec playwright test); then r=ok; else r=FAILED; status=1; fi
      stop_app go locked "$app_" || { r="$r, node check failed"; status=1; }
    else r="FAILED (no node)"; status=1; fi
    echo "   lock: $r"
    continue
  fi
  if [ "$impl" = keyring ]; then
    [ "${E2E_BUS:-}" = own ] || { echo "run keyring on its own: run.sh keyring" >&2; exit 2; }
    echo "== a Go node whose key is in a system keyring"
    ring="$tmp/ring"; mkdir "$ring"; chmod 700 "$ring"; mkdir "$ring/run" "$ring/data"; chmod 700 "$ring/run"
    pass_=$BELUGA_PASSPHRASE; unset BELUGA_PASSPHRASE BELUGA_KEYRING
    # The daemon of this bus. Started with a password it makes or opens its own login keyring, without one it stays shut.
    open_ring="printf ring | HOME='$ring' XDG_RUNTIME_DIR='$ring/run' XDG_DATA_HOME='$ring/data' gnome-keyring-daemon --unlock --replace --components=secrets"
    ring_pid() { dbus-send --session --print-reply=literal --dest=org.freedesktop.DBus / org.freedesktop.DBus.GetConnectionUnixProcessID string:org.freedesktop.secrets 2>/dev/null | awk '{print $2}'; }
    sh -c "$open_ring" >/dev/null 2>&1
    retry 50 sh -c 'dbus-send --session --print-reply --dest=org.freedesktop.DBus / org.freedesktop.DBus.GetNameOwner string:org.freedesktop.secrets >/dev/null 2>&1' || echo "no keyring" >&2
    "$tmp/bin/belugad" --data "$tmp/go-ring" --listen /ip4/127.0.0.1/tcp/0 --lan=false --dht=false --upnp=false 2>"$tmp/ring.node.log" &
    node_=$!; pids="$pids $node_"
    if retry 50 test -S "$tmp/go-ring/api.sock" && cli go "$tmp/go-ring" --json info | grep -q '"protection": *"keyring"'; then
      kill -TERM "$node_"; wait "$node_" 2>/dev/null || true
      kill "$(ring_pid)" 2>/dev/null || true
      retry 25 sh -c '! dbus-send --session --print-reply --dest=org.freedesktop.DBus / org.freedesktop.DBus.GetNameOwner string:org.freedesktop.secrets >/dev/null 2>&1' || true
      start_app go ring; app_=$app_pid
      if (cd "$front" && E2E_SPEC=keyring.spec.ts UNLOCK_KEYRING="$open_ring" ALICE_URL=$app_url pnpm exec playwright test); then r=ok; else r=FAILED; status=1; fi
      stop_app go ring "$app_" || { r="$r, node check failed"; status=1; }
    else r="FAILED (the node didn't keep its key in the keyring)"; status=1; fi
    kill "$(ring_pid)" 2>/dev/null || true
    export BELUGA_PASSPHRASE="$pass_" BELUGA_KEYRING=off
    echo "   keyring: $r"
    continue
  fi
  case $impl in
    history | history-py)
      node_impl=go; many=1150; [ "$impl" = history ] || { node_impl=py; many=400; }
      echo "== a long conversation on $node_impl nodes"
      start_app "$node_impl" hist-alice; alice_pid=$app_pid; alice_url=$app_url
      start_app "$node_impl" hist-bob; bob_pid=$app_pid
      a_dir="$tmp/$node_impl-hist-alice"; b_dir="$tmp/$node_impl-hist-bob"
      retry 50 cli "$node_impl" "$a_dir" info >/dev/null 2>&1; retry 50 cli "$node_impl" "$b_dir" info >/dev/null 2>&1
      cli "$node_impl" "$a_dir" name Alice >/dev/null; cli "$node_impl" "$b_dir" name Bob >/dev/null
      uri_=$(cli "$node_impl" "$a_dir" invite | grep -o 'beluga://invite/[^ ]*' | head -n 1)
      cli "$node_impl" "$b_dir" add "$uri_" --name Alice >/dev/null
      if [ "$node_impl" = go ]; then bobcli=$(printf '["%s","--data","%s"]' "$tmp/bin/beluga" "$b_dir")
      else bobcli=$(printf '["uv","run","--project","%s","beluga","--data","%s"]' "$repo/beluga-py" "$b_dir"); fi
      if (cd "$front" && E2E_SPEC=history.spec.ts MANY=$many ALICE_URL=$alice_url BOB_CLI=$bobcli pnpm exec playwright test); then r=ok; else r=FAILED; status=1; fi
      stop_app "$node_impl" hist-alice "$alice_pid" || { r="$r, node check failed"; status=1; }
      stop_app "$node_impl" hist-bob "$bob_pid" || { r="$r, node check failed"; status=1; }
      echo "   $impl: $r"
      continue ;;
    go | py) ;;
    *) echo "unknown implementation $impl" >&2; exit 2 ;;
  esac
  echo "== two desktop apps on $impl nodes"
  start_app "$impl" alice; alice_pid=$app_pid; alice_url=$app_url
  start_app "$impl" bob; bob_pid=$app_pid; bob_url=$app_url
  if [ "$impl" = go ]; then bobcli=$(printf '["%s","--data","%s"]' "$tmp/bin/beluga" "$tmp/$impl-bob")
  else bobcli=$(printf '["uv","run","--project","%s","beluga","--data","%s"]' "$repo/beluga-py" "$tmp/$impl-bob"); fi
  if (cd "$front" && ALICE_URL=$alice_url BOB_URL=$bob_url ALICE_DATA="$tmp/$impl-alice" BOB_CLI=$bobcli \
    pnpm exec playwright test); then r=ok; else r=FAILED; status=1; fi
  stop_app "$impl" alice "$alice_pid" || { r="$r, node check failed"; status=1; }
  stop_app "$impl" bob "$bob_pid" || { r="$r, node check failed"; status=1; }
  echo "   $impl: $r"
done
exit $status
