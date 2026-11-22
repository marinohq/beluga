#!/usr/bin/env bash
# Beluga testbed, P3 profile: reaching a node behind a home router through a contact who relays (ADR 0005).
#
#   home_c 10.89.10.0/24 --[nat-c: masquerade, no inbound]-- wan 11.89.20.0/24
#   go-x, py-x (behind, --behind-nat)                        go-r, py-r (--relay contacts), go-v, py-v
#
# In the NAT baseline (nat.sh) a public node can never reach a node behind the router first. Here go-x reserves a
# slot on go-r, a contact that relays for contacts only, so its invites carry a relayed address and go-v can reach it.
# py-x, py-r and py-v run the same scenario with the Python prototype's contact relay (spec/py-transport.md).
#
# Usage: bash testbed/p3.sh [--no-build] [--down]      ENGINE=docker to use Docker.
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

compose() { "$ENGINE" compose -f compose.yaml --profile p3 "$@"; }
cli() { timeout 60 "$ENGINE" exec "$1" beluga --data /tmp/beluga "${@:2}"; }
field() { python3 -c 'import json,sys; print(json.load(sys.stdin)[sys.argv[1]])' "$1"; }
ms() { date +%s%3N; }

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

services=(nat-c home-c go-r go-v go-x py-r py-v py-x)
echo "starting the P3 profile (${services[*]})$( ((BUILD)) && echo ", building images first")…"
compose rm -s -f go-x py-x >/dev/null 2>&1 || true
compose rm -s -f nat-c home-c go-r go-v py-r py-v >/dev/null 2>&1 || true
# The node images are built by the default profile's go-a/py-a services; build them here so this profile never runs
# a stale image.
if ((BUILD)); then
  "$ENGINE" compose -f compose.yaml build go-a py-a >"$work/build.log" 2>&1 || { cat "$work/build.log"; exit 1; }
fi
up=(up -d)
((BUILD)) && up+=(--build)
compose "${up[@]}" "${services[@]}" >"$work/up.log" 2>&1 || { cat "$work/up.log"; exit 1; }
"$ENGINE" logs nat-c 2>&1 | grep -q "router up" || { echo "the router did not start:" >&2; "$ENGINE" logs nat-c >&2; exit 1; }
for c in go-r go-v go-x py-r py-v py-x; do
  for _ in $(seq 60); do cli "$c" info >/dev/null 2>&1 && break; sleep 1; done
  cli "$c" info >/dev/null 2>&1 || { echo "$c did not come up" >&2; "$ENGINE" logs --tail 20 "$c" >&2; exit 1; }
done

declare -A R T
step() { # step <key> <command…>: records works/failed and the wall time in ms
  local t0; t0=$(ms)
  if "${@:2}" >"$work/${1//,/_}.out" 2>&1; then R[$1]=works; else R[$1]=failed; fi
  T[$1]=$(($(ms) - t0))
}

head -c $((8 << 20)) /dev/urandom >"$work/blob.bin"
want=$(sha256sum "$work/blob.bin" | cut -c1-64)

run() { # run <impl> <relayed-address marker>
  local impl=$1 marker=$2 x=$1-x r=$1-r v=$1-v t0 got
  echo "── $impl: $x (behind the router), $r (relay), $v (public)"
  # 1. Both make the relay a contact. The node behind the router can, because it dials out.
  step "$impl,x_add_r" cli "$x" add "$(cli "$r" invite --ttl 600)" --name relay
  step "$impl,v_add_r" cli "$v" add "$(cli "$r" invite --ttl 600)" --name relay
  # 2. The node behind the router attaches to (Go: reserves a slot on) its contact; its addresses gain a relayed one.
  t0=$(ms)
  R[$impl,reserve]=failed
  for _ in $(seq 60); do
    if cli "$x" --json info | grep -q "$marker"; then R[$impl,reserve]=works; break; fi
    sleep 1
  done
  T[$impl,reserve]=$(($(ms) - t0))
  # 3. The step that is blocked in nat.sh: the public node redeems the invite of the node behind the router.
  step "$impl,v_add_x" cli "$v" add "$(cli "$x" invite --ttl 600)" --name behind
  # 4–5. Traffic from the public side.
  step "$impl,v_msg_x" cli "$v" send behind "hello through the relay"
  "$ENGINE" cp "$work/blob.bin" "$v:/tmp/blob.bin"
  step "$impl,v_file_x" cli "$v" file behind /tmp/blob.bin
  rm -f "$work/got.bin"
  got=$("$ENGINE" cp "$x:/tmp/beluga/downloads/blob.bin" "$work/got.bin" 2>/dev/null && sha256sum "$work/got.bin" | cut -c1-64 || true)
  if [[ $got == "$want" ]]; then R[$impl,sha]=match; else R[$impl,sha]=mismatch; fi
  T[$impl,sha]=0
}

run go p2p-circuit
run py relay:

echo
cell() { local v=${R[$1]:-?}; [[ ${T[$1]:-0} -gt 0 ]] && v+=" (${T[$1]} ms)"; printf '%s' "$v"; }
printf '%-48s %-22s %s\n' "step" "Go (libp2p)" "Python (raw sockets)"
printf '%-48s %-22s %s\n' "----" "-----------" "--------------------"
for k in x_add_r:"behind node adds the relay contact" v_add_r:"public node adds the relay contact" \
         reserve:"behind node is reachable through the relay" v_add_x:"public redeems behind invite (blocked in nat.sh)" \
         v_msg_x:"public -> behind message" v_file_x:"public -> behind file (8 MiB)" sha:"file SHA-256"; do
  printf '%-48s %-22s %s\n' "${k#*:}" "$(cell "go,${k%%:*}")" "$(cell "py,${k%%:*}")"
done
echo
fails=0
for impl in go py; do
  for k in x_add_r v_add_r reserve v_add_x v_msg_x v_file_x; do [[ ${R[$impl,$k]} == works ]] || fails=1; done
  [[ ${R[$impl,sha]} == match ]] || fails=1
done
if ((fails)); then
  echo "Some steps failed. Logs: $ENGINE logs <container>"
else
  echo "A contact who relays makes the node behind the router reachable, in both implementations. Times include"
  echo "starting the CLI in the container. Go may move the connection off the relay with hole punching (DCUtR);"
  echo "the Python relay splices the two Noise streams for the whole session."
fi

if ((DOWN)); then
  compose down >/dev/null 2>&1
  echo "containers stopped and removed"
fi
((fails == 0))
