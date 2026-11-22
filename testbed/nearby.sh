#!/usr/bin/env bash
# Beluga testbed, nearby profile: a Go node and a Python node on the Bluetooth profile (spec/py-transport.md,
# ADR 0006). Containers have no radios, so go-n carries the profile over TCP (--nearby-tcp, evaluation only); the
# bytes are the same as over RFCOMM. It is the one place where the two implementations talk to each other.
#
# Usage: bash testbed/nearby.sh [--no-build] [--down]      ENGINE=docker to use Docker.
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

compose() { "$ENGINE" compose -f compose.yaml --profile nearby "$@"; }
cli() { timeout 60 "$ENGINE" exec "$1" beluga --data /tmp/beluga "${@:2}"; }
field() { python3 -c 'import json,sys; print(json.load(sys.stdin)[sys.argv[1]])' "$1"; }
ms() { date +%s%3N; }

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

if ((BUILD)); then
  "$ENGINE" compose -f compose.yaml build go-a py-a >"$work/build.log" 2>&1 || { cat "$work/build.log"; exit 1; }
fi
compose rm -s -f go-n py-n >/dev/null 2>&1 || true
compose up -d go-n py-n >"$work/up.log" 2>&1 || { cat "$work/up.log"; exit 1; }
for c in go-n py-n; do
  for _ in $(seq 60); do cli "$c" info >/dev/null 2>&1 && break; sleep 1; done
  cli "$c" info >/dev/null 2>&1 || { echo "$c did not come up" >&2; "$ENGINE" logs --tail 20 "$c" >&2; exit 1; }
done

declare -A R T
step() {
  local t0; t0=$(ms)
  if "${@:2}" >"$work/$1.out" 2>&1; then R[$1]=works; else R[$1]=failed; fi
  T[$1]=$(($(ms) - t0))
}
sha_check() { # sha_check <key> <container> <file>
  rm -f "$work/got.bin"
  if "$ENGINE" cp "$2:/tmp/beluga/downloads/$3" "$work/got.bin" 2>/dev/null &&
    [[ $(sha256sum <"$work/got.bin") == $(sha256sum <"$work/$3") ]]; then R[$1]=match; else R[$1]=mismatch; fi
  T[$1]=0
}

g_short=$(cli go-n --json info | field short)
p_short=$(cli py-n --json info | field short)
echo "── go-n ${g_short:0:8}… (Go, nearby profile over TCP) and py-n ${p_short:0:8}… (Python)"

step py_adds_go cli py-n add "$(cli go-n invite --ttl 600)" --name gopher
step py_msg_go cli py-n send gopher "hello from Python"
step go_msg_py cli go-n send "$p_short" "hello from Go"
head -c $((2 << 20)) /dev/urandom >"$work/to-go.bin"
head -c $((2 << 20)) /dev/urandom >"$work/to-py.bin"
"$ENGINE" cp "$work/to-go.bin" py-n:/tmp/to-go.bin
"$ENGINE" cp "$work/to-py.bin" go-n:/tmp/to-py.bin
step py_file_go cli py-n file gopher /tmp/to-go.bin
sha_check sha_go go-n to-go.bin
step go_file_py cli go-n file "$p_short" /tmp/to-py.bin
sha_check sha_py py-n to-py.bin
# Python's history shows what Go sent, so the bytes really crossed implementations.
if cli py-n history gopher 2>/dev/null | grep -q "hello from Go"; then R[seen]=yes; else R[seen]=no; fi
T[seen]=0

echo
printf '%-40s %s\n' "step" "result"
printf '%-40s %s\n' "----" "------"
row() { local v=${R[$2]}; [[ ${T[$2]} -gt 0 ]] && v+=" (${T[$2]} ms)"; printf '%-40s %s\n' "$1" "$v"; }
row "Python redeems Go's invite (XX)" py_adds_go
row "Python -> Go message (IK)" py_msg_go
row "Go -> Python message (IK)" go_msg_py
row "Python -> Go file (2 MiB)" py_file_go
row "  SHA-256" sha_go
row "Go -> Python file (2 MiB)" go_file_py
row "  SHA-256" sha_py
row "Python's history shows Go's message" seen
echo
fails=0
for k in py_adds_go py_msg_go go_msg_py py_file_go go_file_py; do [[ ${R[$k]} == works ]] || fails=1; done
[[ ${R[sha_go]} == match && ${R[sha_py]} == match && ${R[seen]} == yes ]] || fails=1
if ((fails)); then
  echo "Some steps failed. Logs: $ENGINE logs go-n / py-n"
else
  echo "Go and Python interoperate on the nearby profile: the same handshake and frames that Bluetooth carries."
  echo "The radio itself needs two laptops (beluga-web docs, \"Nearby mode\")."
fi
if ((DOWN)); then
  compose down >/dev/null 2>&1
  echo "containers stopped and removed"
fi
((fails == 0))
