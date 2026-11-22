#!/usr/bin/env bash
# Beluga testbed, NAT profile: one node of each implementation behind a home router (masquerading NAT, no inbound),
# one of each on the public "wan". It records what works today, as the baseline for P3 (hole punching, relays).
#
#   home_c 10.89.10.0/24 --[nat-c]-- wan 11.89.20.0/24
#   go-c, py-c (behind the router)      go-w, py-w (public)
#
# Usage: bash testbed/nat.sh [--no-build] [--down]      ENGINE=docker to use Docker.
# Output never shows invites or addresses in full (AGENTS.md guardrails).
set -euo pipefail
cd "$(dirname "$0")"

ENGINE=${ENGINE:-podman}
BUILD=1 DOWN=0
for arg in "$@"; do
  case $arg in
    --no-build) BUILD=0 ;;
    --down) DOWN=1 ;;
    *) echo "unknown option: $arg" >&2; exit 2 ;;
  esac
done

compose() { "$ENGINE" compose -f compose.yaml --profile nat "$@"; }
cli() { # cli <container> <args...>; capped so an unreachable peer can't stall the run
  local c=$1; shift
  case $c in
    go-*) timeout 45 "$ENGINE" exec "$c" beluga --data /tmp/beluga "$@" ;;
    py-*) timeout 45 "$ENGINE" exec "$c" beluga --data /tmp/beluga "$@" ;;
  esac
}
field() { python3 -c 'import json,sys; print(json.load(sys.stdin)[sys.argv[1]])' "$1"; }

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

services=(nat-c home-c go-c py-c go-w py-w)
echo "starting the NAT profile (${services[*]})$( ((BUILD)) && echo ", building images first")…"
# Fresh containers every run. Podman can't force-recreate home-c while go-c/py-c share its network namespace, so the
# old ones are removed first, dependants before home-c.
compose rm -s -f go-c py-c >/dev/null 2>&1 || true
compose rm -s -f nat-c home-c go-w py-w >/dev/null 2>&1 || true
# The node images are built by the default profile's go-a/py-a services; build them here so this profile never runs
# a stale image.
if ((BUILD)); then
  "$ENGINE" compose -f compose.yaml build go-a py-a >"$work/build.log" 2>&1 || { cat "$work/build.log"; exit 1; }
fi
up=(up -d)
((BUILD)) && up+=(--build)
compose "${up[@]}" "${services[@]}" >"$work/up.log" 2>&1 || { cat "$work/up.log"; exit 1; }
"$ENGINE" logs nat-c 2>&1 | grep -q "router up" || { echo "the router did not start:" >&2; "$ENGINE" logs nat-c >&2; exit 1; }

for c in go-c py-c go-w py-w; do
  for _ in $(seq 60); do cli "$c" info >/dev/null 2>&1 && break; sleep 1; done
  cli "$c" info >/dev/null 2>&1 || { echo "$c did not come up" >&2; "$ENGINE" logs --tail 20 "$c" >&2; exit 1; }
done

declare -A R
try() { # try <key> <command…>: records works/blocked
  if "${@:2}" >/dev/null 2>&1; then R[$1]=works; else R[$1]=blocked; fi
}

run() { # run <impl> <behind> <public>
  local impl=$1 c=$2 w=$3 inv w_short c_short
  echo "── $impl: $c (behind the router) and $w (public)"
  w_short=$(cli "$w" --json info | field short)
  c_short=$(cli "$c" --json info | field short)

  # 1. inbound first, while no connection exists between the two
  inv=$(cli "$c" invite --ttl 600)
  try "$impl,in_add" cli "$w" add "$inv" --name behind
  # 2–3. outbound: the node behind the router opens the connection
  inv=$(cli "$w" invite --ttl 600)
  try "$impl,out_add" cli "$c" add "$inv" --name public
  try "$impl,out_msg" cli "$c" send public "hello from behind the router"
  # 4. back the other way, right after: Go reuses the connection the node behind the router opened; Python opens a
  #    new TCP connection per stream, which the router drops
  try "$impl,in_msg" cli "$w" send "$c_short" "hello from the wan"
  echo "   done ($c is ${c_short:0:8}…, $w is ${w_short:0:8}…)"
}

run go go-c go-w
run py py-c py-w

echo
# step:expected-for-Go:expected-for-Python
expect=(in_add:blocked:blocked out_add:works:works out_msg:works:works in_msg:works:blocked)
printf '%s\n' "${expect[@]}" | while IFS=: read -r step want_go want_py; do
  printf '%s\t%s\t%s\t%s\t%s\n' "$step" "$want_go" "$want_py" "${R[go,$step]}" "${R[py,$step]}"
done | python3 -c '
import sys
labels = {"in_add": "1. public redeems behind invite", "out_add": "2. behind redeems public invite",
          "out_msg": "3. behind -> public message", "in_msg": "4. public -> behind, right after"}
rows = [("", "Go (expected)", "Python (expected)")]
odd = []
for line in sys.stdin:
    step, want_go, want_py, go, py = line.rstrip("\n").split("\t")
    rows.append((labels[step], f"{go} ({want_go})", f"{py} ({want_py})"))
    odd += [f"{labels[step]} ({impl}): {got}, expected {want}"
            for impl, got, want in (("Go", go, want_go), ("Python", py, want_py)) if got != want]
w = [max(len(r[i]) for r in rows) + 3 for i in range(3)]
for i, r in enumerate(rows):
    print("".join(c.ljust(x) for c, x in zip(r, w)).rstrip())
    if i == 0:
        print("".join("-" * (x - 3) + "   " for x in w).rstrip())
print()
if odd:
    print("Different from the baseline:")
    print("\n".join("  " + o for o in odd))
else:
    print("Matches the baseline. A node behind the router can reach out, but nobody can reach it first: inbound")
    print("needs hole punching or a relay (P3, ADR 0005). Go can answer back over the connection the node behind")
    print("the router opened, for as long as it stays open; Python dials a new connection per stream, so it cannot.")
'

if ((DOWN)); then
  compose down >/dev/null 2>&1
  echo "containers stopped and removed"
fi
