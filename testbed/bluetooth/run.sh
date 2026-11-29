#!/usr/bin/env bash
# Bluetooth nearby mode on two laptops (ADR 0006): one laptop serves, the other connects and measures.
#
#   laptop A:  bash testbed/bluetooth/run.sh serve  --impl go|py            # writes an invite to bt-invite.txt
#   laptop B:  bash testbed/bluetooth/run.sh client --impl go|py --invite bt-invite.txt
#   both:      bash testbed/bluetooth/run.sh stop
#
# Nodes listen on loopback only, so the only way between the laptops is Bluetooth (turn Wi-Fi off too, for the demo).
# The client adds the server, sends a message, then runs `beluga bench` over the radio: chat latency and file
# throughput at small sizes. Results go to testbed/results/bt-<stamp>/raw.jsonl and are summarised by
# testbed/bench_report.py. Run the four pairs: go->go, py->py, go->py, py->go (the last two are the interop test).
set -euo pipefail
cd "$(dirname "$0")/../.."
ROOT=$PWD
MODE=${1:-}; shift || true
IMPL=go INVITE="" CH=7 COUNT=200
while (($#)); do
  case $1 in
    --impl) IMPL=$2; shift ;;
    --invite) INVITE=$2; shift ;;
    --channel) CH=$2; shift ;;
    --count) COUNT=$2; shift ;;
    *) echo "unknown option: $1" >&2; exit 2 ;;
  esac
  shift
done
DATA=${XDG_RUNTIME_DIR:-/tmp}/beluga-bt-$IMPL # short path: the API socket path must stay under 104 bytes
log() { printf '%s  %s\n' "$(date +%H:%M:%S)" "$*" >&2; }

cli() {
  if [[ $IMPL == go ]]; then "$ROOT/beluga-go/bin/beluga" --data "$DATA" "$@"; else
    "$ROOT/beluga-py/.venv/bin/beluga" --data "$DATA" "$@"; fi
}

start_node() {
  mkdir -p "$DATA"
  if [[ $IMPL == go ]]; then
    [[ -x beluga-go/bin/belugad ]] || (cd beluga-go && make build)
    BELUGA_KEYRING=off nohup beluga-go/bin/belugad --data "$DATA" --listen /ip4/127.0.0.1/tcp/0 --upnp=false --nearby --bt-channel "$CH" \
      >"$DATA/node.log" 2>&1 </dev/null &
    echo $! >"$DATA/node.pid"
  else
    # Run the venv's entry point directly (not `uv run`), so the PID is the node itself.
    (cd beluga-py && uv sync --quiet)
    nohup beluga-py/.venv/bin/beluga --data "$DATA" run --listen 127.0.0.1:0 --nearby --bt-channel "$CH" \
      >"$DATA/node.log" 2>&1 </dev/null &
    echo $! >"$DATA/node.pid"
  fi
  for _ in $(seq 60); do cli info >/dev/null 2>&1 && return 0; sleep 0.5; done
  log "the node did not start; log: $DATA/node.log"; tail -5 "$DATA/node.log" >&2; exit 1
}

case $MODE in
  serve)
    start_node
    cli --json info | grep -q '"bt:' || { log "no bt: hint: is --nearby working? see $DATA/node.log"; exit 1; }
    cli invite --ttl 7200 >bt-invite.txt
    log "invite written to $ROOT/bt-invite.txt (it contains this laptop's Bluetooth address). Copy it to laptop B."
    log "leave this node running; stop it later with: bash testbed/bluetooth/run.sh stop"
    ;;
  client)
    [[ -f $INVITE ]] || { echo "--invite FILE is required" >&2; exit 2; }
    start_node
    stamp=$(date +%Y%m%d-%H%M%S)
    out=testbed/results/bt-$stamp
    mkdir -p "$out"
    peer_impl=$(python3 -c 'import sys; print(sys.argv[1])' "${PEER_IMPL:-unknown}")
    subj="$IMPL-to-$peer_impl"
    record() { python3 -c '
import json, sys
for line in sys.stdin:
    if line.startswith("{"):
        d = json.loads(line); d.update(scenario="bluetooth", subject=sys.argv[1], rep=1); print(json.dumps(d))
' "$subj" >>"$out/raw.jsonl"; }
    t0=$(date +%s%3N)
    cli add "$(cat "$INVITE")" --name peer >/dev/null
    t1=$(date +%s%3N)
    cli send peer "hello over Bluetooth" >/dev/null
    t2=$(date +%s%3N)
    printf '{"impl":"%s","kind":"path","setup_ms":%s,"direct":true,"to_direct_ms":null,"samples_ms":[],"errors":0,"first_message_ms":%s}\n' \
      "$IMPL" "$((t1 - t0))" "$((t2 - t1))" | record
    log "contact added over Bluetooth in $((t1 - t0)) ms (includes CLI start); measuring…"
    cli bench chat peer --count "$COUNT" | record
    for s in 65536 1048576; do cli bench file peer --count 5 --size "$s" | record; done
    { echo "kernel: $(uname -r)"; echo "bluez: $(bluetoothctl --version 2>/dev/null)"; echo "impl: $IMPL -> ${PEER_IMPL:-unknown}"; } >"$out/meta.txt"
    python3 testbed/bench_report.py "$out"
    log "done. Set PEER_IMPL=go|py next time to label the pair."
    ;;
  stop)
    for f in "${XDG_RUNTIME_DIR:-/tmp}"/beluga-bt-*/node.pid; do
      [[ -f $f ]] || continue
      kill "$(cat "$f")" 2>/dev/null || true
      rm -f "$f"
    done
    log "nodes stopped (data kept in ${XDG_RUNTIME_DIR:-/tmp}/beluga-bt-*)"
    ;;
  *)
    echo "usage: run.sh serve|client|stop [--impl go|py] [--invite FILE] [--channel N] [--count N]" >&2
    exit 2
    ;;
esac
