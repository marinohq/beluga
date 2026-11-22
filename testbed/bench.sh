#!/usr/bin/env bash
# Beluga testbed benchmark harness (Chapter 4). Every measurement is one JSON line in results/<stamp>/raw.jsonl;
# testbed/bench_report.py turns that into CSV summaries.
#
#   lan   Go (go-a/go-b), Python with the GIL (py-a/py-b) and free-threaded Python 3.14t (ft-a/ft-b), each pair on one
#         container LAN: chat latency, chat scaling with concurrent senders, file throughput by size, concurrent
#         files, and container memory.
#   nat2  both peers behind their own home routers: Go with DCUtR hole punching, Go relay-only, Python (relay only,
#         ADR 0010) and the tailcat baseline (own DERP relay, ADR 0002): setup time, direct path or not, latency
#         and throughput.
#
# Usage: bash testbed/bench.sh [lan|nat2|all] [--reps N] [--quick] [--no-build]      ENGINE=docker to use Docker.
# Timings come from `beluga bench` inside the sender container, on open API connections, so CLI start-up is not
# counted. Output never shows invites or addresses in full (AGENTS.md guardrails).
set -euo pipefail
cd "$(dirname "$0")"

ENGINE=${ENGINE:-podman}
WHAT=all REPS=3 QUICK=0 BUILD=1
while (($#)); do
  case $1 in
    lan | nat2 | all) WHAT=$1 ;;
    --reps) REPS=$2; shift ;;
    --quick) QUICK=1 ;;
    --no-build) BUILD=0 ;;
    *) echo "unknown option: $1" >&2; exit 2 ;;
  esac
  shift
done

stamp=$(date +%Y%m%d-%H%M%S)
out="results/$stamp"
mkdir -p "$out"
raw="$out/raw.jsonl"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

compose() { "$ENGINE" compose -f compose.yaml "$@"; }
cli() { timeout 300 "$ENGINE" exec "$1" beluga --data /tmp/beluga "${@:2}"; }
field() { python3 -c 'import json,sys; print(json.load(sys.stdin)[sys.argv[1]])' "$1"; }
ms() { date +%s%3N; }
log() { printf '%s  %s\n' "$(date +%H:%M:%S)" "$*" >&2; }

# record <scenario> <subject> <rep> <json…>: tag one result line and append it to raw.jsonl.
record() {
  python3 -c '
import json, sys
scen, subj, rep = sys.argv[1], sys.argv[2], int(sys.argv[3])
for line in sys.stdin:
    line = line.strip()
    if line.startswith("{"):
        d = json.loads(line)
        d.update(scenario=scen, subject=subj, rep=rep)
        print(json.dumps(d))
' "$1" "$2" "$3" >>"$raw"
}

# mem <scenario> <subject> <rep> <phase> <container…>: container memory as podman/docker reports it.
mem() {
  local scen=$1 subj=$2 rep=$3 phase=$4 c
  shift 4
  for c in "$@"; do
    "$ENGINE" stats --no-stream --format json "$c" 2>/dev/null | python3 -c '
import json, re, sys
scen, subj, rep, phase, c = sys.argv[1:6]
d = json.load(sys.stdin)
d = d[0] if isinstance(d, list) else d
raw = str(d.get("mem_usage") or d.get("MemUsage") or "")
m = re.match(r"\s*([\d.]+)\s*([kKMG]?i?B)", raw)
unit = {"B": 1, "kB": 1e3, "KB": 1e3, "KiB": 1024, "MB": 1e6, "MiB": 1 << 20, "GB": 1e9, "GiB": 1 << 30}
mib = float(m.group(1)) * unit.get(m.group(2), 1) / (1 << 20) if m else None
print(json.dumps({"kind": "mem", "phase": phase, "container": c, "mem_mib": mib,
                  "scenario": scen, "subject": subj, "rep": int(rep)}))
' "$scen" "$subj" "$rep" "$phase" "$c" >>"$raw" || true
  done
}

wait_up() { local c; for c in "$@"; do
  for _ in $(seq 90); do cli "$c" info >/dev/null 2>&1 && break; sleep 1; done
  cli "$c" info >/dev/null 2>&1 || { log "$c did not come up"; "$ENGINE" logs --tail 20 "$c" >&2; return 1; }
done; }

if ((QUICK)); then
  CHAT_N=100 SCALE=(1 8) SIZES=(1048576 16777216) FILE_N=3 CONC_FILES=2
else
  CHAT_N=500 SCALE=(1 4 16 64) SIZES=(1048576 16777216 67108864) FILE_N=5 CONC_FILES=2
fi
# CONC_FILES is 2 since 2026-11-21: a node takes at most 2 incoming transfers per contact (limits, Foundations A), so
# 4 at once from one contact measured refusals. The 2026-11-20 run, from before the limit, used 4.

if ((BUILD)); then
  log "building images (Go, Python, free-threaded Python, router, DERP, tailcat)…"
  compose build go-a py-a nat-c >"$work/build.log" 2>&1 || { cat "$work/build.log"; exit 1; }
  compose --profile bench build ft-a >>"$work/build.log" 2>&1 || { cat "$work/build.log"; exit 1; }
  compose --profile nat2 build derp tc-2 >>"$work/build.log" 2>&1 || { cat "$work/build.log"; exit 1; }
fi

# ---------------------------------------------------------------------------------------------------------- lan
bench_lan_pair() { # <subject> <a> <b> <rep>
  local subj=$1 a=$2 b=$3 rep=$4 c n s
  compose --profile bench rm -s -f "$a" "$b" >/dev/null 2>&1 || true
  compose --profile bench up -d "$a" "$b" >"$work/up.log" 2>&1 || { cat "$work/up.log"; return 1; }
  wait_up "$a" "$b"
  mem lan "$subj" "$rep" idle "$a" "$b"
  cli "$b" add "$(cli "$a" invite --ttl 3600)" --name a >/dev/null
  cli "$b" send a warmup >/dev/null
  log "lan/$subj rep $rep: chat latency"
  cli "$b" bench chat a --count "$CHAT_N" | record lan "$subj" "$rep"
  for c in "${SCALE[@]}"; do
    n=$((c * 50 > 200 ? c * 50 : 200))
    log "lan/$subj rep $rep: chat scaling c=$c"
    cli "$b" bench chat a --count "$n" --concurrency "$c" | record lan "$subj" "$rep"
  done
  mem lan "$subj" "$rep" after-chat "$a" "$b"
  for s in "${SIZES[@]}"; do
    log "lan/$subj rep $rep: file $((s >> 20)) MiB"
    cli "$b" bench file a --count "$FILE_N" --size "$s" | record lan "$subj" "$rep"
  done
  log "lan/$subj rep $rep: $CONC_FILES concurrent 16 MiB files"
  cli "$b" bench file a --count $((CONC_FILES * 2)) --concurrency "$CONC_FILES" --size 16777216 | record lan "$subj" "$rep"
  mem lan "$subj" "$rep" after-files "$a" "$b"
  compose --profile bench rm -s -f "$a" "$b" >/dev/null 2>&1 || true
}

run_lan() {
  local rep
  for rep in $(seq "$REPS"); do
    bench_lan_pair go go-a go-b "$rep"
    bench_lan_pair py-gil py-a py-b "$rep"
    bench_lan_pair py-ft ft-a ft-b "$rep"
  done
}

# --------------------------------------------------------------------------------------------------------- nat2
nat2_up() { # fresh routers and the given nodes
  compose --profile nat2 rm -s -f go-p1 go-p2 go-q1 go-q2 py-p1 py-p2 py-q1 py-q2 tc-2 >/dev/null 2>&1 || true
  compose --profile nat2 rm -s -f nat-c home-c nat-d home-d go-rl py-rl derp >/dev/null 2>&1 || true
  compose --profile nat2 up -d nat-c home-c nat-d home-d "$@" >"$work/up.log" 2>&1 || { cat "$work/up.log"; return 1; }
}

# links <node> <relay short>: "direct relayed" counts for the node's link to its peer (not the relay).
links() {
  cli "$1" --json info | python3 -c '
import json, sys
ls = [l for l in json.load(sys.stdin).get("links", []) if l["contact"] != sys.argv[1]]
print(sum(l["direct"] for l in ls), sum(l["relayed"] for l in ls))' "$2"
}

bench_nat2_beluga() { # <subject> <x1> <x2> <relay> <rep> <attached marker>
  local subj=$1 x1=$2 x2=$3 r=$4 rep=$5 marker=$6 t0 setup direct to_direct d rl
  nat2_up "$r" "$x1" "$x2"
  wait_up "$r" "$x1" "$x2"
  rl=$(cli "$r" --json info | field short)
  cli "$x1" add "$(cli "$r" invite --ttl 3600)" --name relay >/dev/null
  cli "$x2" add "$(cli "$r" invite --ttl 3600)" --name relay >/dev/null
  for c in "$x1" "$x2"; do # attached/reserved, and (Go) knows its public address
    for _ in $(seq 60); do
      if cli "$c" --json info | grep -q "$marker"; then
        [[ $subj != go-* ]] && break
        cli "$c" --json info | grep -qE '11\.89\.20\.[23]/' && break
      fi
      sleep 1
    done
  done
  log "nat2/$subj rep $rep: first contact through the relay"
  t0=$(ms)
  if cli "$x1" add "$(cli "$x2" invite --ttl 3600)" --name peer >/dev/null && cli "$x1" send peer hello >/dev/null; then
    setup=$(($(ms) - t0))
  else
    setup=-1
  fi
  direct=false to_direct=null
  if [[ $subj == py-punch && $setup -ge 0 ]]; then # Python punches per file stream (ADR 0010)
    head -c 1 /dev/zero >"$work/one.bin" && "$ENGINE" cp "$work/one.bin" "$x1:/tmp/one.bin" >/dev/null
    t0=$(ms)
    if cli "$x1" file peer /tmp/one.bin >/dev/null &&
      cli "$x1" --json info | python3 -c 'import json,sys; sys.exit(sys.argv[1] not in json.load(sys.stdin)["punched"])' \
        "$(cli "$x2" --json info | field short)"; then
      direct=true; to_direct=$(($(ms) - t0))
    fi
  elif [[ $subj == go-* && $setup -ge 0 ]]; then
    t0=$(ms)
    for _ in $(seq 75); do
      read -r d _ < <(links "$x1" "$rl")
      if ((d > 0)); then direct=true; to_direct=$(($(ms) - t0)); break; fi
      sleep 0.2
    done
  fi
  printf '{"impl":"%s","kind":"path","setup_ms":%s,"direct":%s,"to_direct_ms":%s,"samples_ms":[],"errors":%s}\n' \
    "$subj" "$setup" "$direct" "$to_direct" "$((setup < 0))" | record nat2 "$subj" "$rep"
  if ((setup >= 0)); then
    log "nat2/$subj rep $rep: latency and throughput (direct=$direct)"
    cli "$x1" bench chat peer --count $((CHAT_N / 2)) | record nat2 "$subj" "$rep"
    cli "$x1" bench file peer --count "$FILE_N" --size 16777216 | record nat2 "$subj" "$rep"
  fi
}

bench_nat2_tailcat() { # <rep>
  local rep=$1 addr=""
  nat2_up derp tc-2
  for _ in $(seq 60); do addr=$("$ENGINE" logs tc-2 2>/dev/null | grep -m1 '^tc' || true); [[ -n $addr ]] && break; sleep 1; done
  [[ -n $addr ]] || { log "tc-2 printed no tailcat address"; return 1; }
  log "nat2/tailcat rep $rep: path, latency and throughput"
  timeout 300 "$ENGINE" run --rm --network container:home-c localhost/beluga-tcbench:testbed client --addr "$addr" \
    --count $((CHAT_N / 2)) --size 16777216 --transfers "$FILE_N" | record nat2 tailcat "$rep"
}

run_nat2() {
  local rep
  for rep in $(seq "$REPS"); do
    bench_nat2_beluga go-punch go-p1 go-p2 go-rl "$rep" p2p-circuit
    bench_nat2_beluga go-relay go-q1 go-q2 go-rl "$rep" p2p-circuit
    bench_nat2_beluga py-relay py-p1 py-p2 py-rl "$rep" relay:
    bench_nat2_beluga py-punch py-q1 py-q2 py-rl "$rep" relay:
    bench_nat2_tailcat "$rep"
  done
  compose --profile nat2 down >/dev/null 2>&1 || true
}

{
  echo "stamp: $stamp"
  echo "what: $WHAT, reps: $REPS, quick: $QUICK"
  echo "host: $(uname -srm), $(nproc) CPUs, $(awk '/MemTotal/ {printf "%.1f GiB", $2/1048576}' /proc/meminfo)"
  echo "engine: $("$ENGINE" --version)"
} >"$out/meta.txt"

case $WHAT in
  lan) run_lan ;;
  nat2) run_nat2 ;;
  all) run_lan; run_nat2 ;;
esac
compose --profile bench --profile nat2 down >/dev/null 2>&1 || true
log "raw results: testbed/$raw ($(wc -l <"$raw") lines)"
python3 bench_report.py "$out"
python3 bench_charts.py "$out" >/dev/null && log "charts: testbed/$out/charts/"
