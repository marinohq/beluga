#!/usr/bin/env bash
# Beluga testbed demo: the same scenario on a Go pair and a Python pair, side by side.
#   1. b creates a one-time invite        4. b replies to a
#   2. a redeems it (both add a contact)  5. a sends b a file (checked by SHA-256 on the host)
#   3. a sends b a message                6. the invite can't be used twice
# Go and Python don't interoperate on the wire (ADR 0004), so the pairs are compared, never mixed.
#
# Usage: bash testbed/demo.sh [--no-build] [--down]
#   --no-build  reuse the built images      --down  stop and remove the containers afterwards
# Every run starts from fresh containers (new identities, no contacts), so runs are repeatable.
# ENGINE=docker bash testbed/demo.sh       to use Docker instead of Podman.
#
# Output never shows an invite or an address in full (AGENTS.md guardrails): invites are cut to their prefix.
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

compose() { "$ENGINE" compose -f compose.yaml "$@"; }
cli() { # cli <container> <args...>: the node's own CLI, against its API socket
  local c=$1; shift
  case $c in
    go-*) "$ENGINE" exec "$c" beluga --data /tmp/beluga "$@" ;;
    py-*) "$ENGINE" exec "$c" beluga --data /tmp/beluga "$@" ;;
  esac
}
field() { python3 -c 'import json,sys; d=json.load(sys.stdin); print(d[sys.argv[1]] if not isinstance(d[sys.argv[1]], list) else len(d[sys.argv[1]]))' "$1"; }
now_ms() { date +%s%3N; }
mask() { printf '%s…' "${1:0:16}"; } # an invite is a secret until used: show only its scheme and prefix

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

echo "starting fresh go-a, go-b, py-a, py-b$( ((BUILD)) && echo " (building images first)")…"
up=(up -d --force-recreate)
((BUILD)) && up+=(--build)
compose "${up[@]}" >"$work/up.log" 2>&1 || { cat "$work/up.log"; exit 1; }

wait_ready() { # the API socket answers once the node is up
  local c=$1
  for _ in $(seq 60); do
    cli "$c" info >/dev/null 2>&1 && return 0
    sleep 1
  done
  echo "$c did not come up; logs:" >&2
  "$ENGINE" logs --tail 30 "$c" >&2
  return 1
}
for c in go-a go-b py-a py-b; do wait_ready "$c"; done

declare -A R # results: R[<impl>,<step>]

run_pair() { # run_pair <impl> <a> <b>
  local impl=$1 a=$2 b=$3 src=/tmp/payload.bin t inv a_short got

  echo
  echo "── $impl: $a ↔ $b"

  # 0. baseline: one CLI call that never touches the network (start-up + local API round trip)
  t=$(now_ms)
  cli "$a" info >/dev/null
  R[$impl,base]="$(($(now_ms) - t)) ms"

  # 1. invite
  inv=$(cli "$b" invite --ttl 600)
  echo "   $b invite: $(mask "$inv")"
  R[$impl,invite]="ok"

  # 2. redeem
  t=$(now_ms)
  cli "$a" add "$inv" --name "$b" >/dev/null
  R[$impl,add]="$(($(now_ms) - t)) ms"
  a_short=$(cli "$a" --json info | field short)
  got=$(cli "$b" --json contacts | field contacts)
  [[ $got == 1 ]] || { echo "   $b has $got contacts, expected 1" >&2; exit 1; }
  echo "   $a added $b; $b now lists $a ($a_short)"

  # 3. a → b
  t=$(now_ms)
  cli "$a" send "$b" "hello from $a" >/dev/null
  R[$impl,send]="$(($(now_ms) - t)) ms"
  cli "$b" history "$a_short" | grep -q "hello from $a" || { echo "   $b did not get the message" >&2; exit 1; }
  echo "   $a → $b delivered and in $b's history"

  # 4. b → a
  t=$(now_ms)
  cli "$b" send "$a_short" "hi $a, $b here" >/dev/null
  R[$impl,reply]="$(($(now_ms) - t)) ms"
  cli "$a" history "$b" | grep -q "hi $a, $b here" || { echo "   $a did not get the reply" >&2; exit 1; }
  echo "   $b → $a delivered and in $a's history"

  # 5. file, checked end to end: the same random payload for both pairs
  local name size
  name=$(basename "$src")
  "$ENGINE" cp "$work/payload.bin" "$a:$src"
  t=$(now_ms)
  cli "$a" file "$b" "$src" >/dev/null
  R[$impl,file]="$(($(now_ms) - t)) ms"
  mkdir -p "$work/$impl/sent" "$work/$impl/got"
  cp "$work/payload.bin" "$work/$impl/sent/$name"
  for _ in $(seq 20); do # the receiver finishes writing just after the sender's call returns
    "$ENGINE" cp "$b:/tmp/beluga/downloads/$name" "$work/$impl/got/$name" 2>/dev/null && break
    sleep 0.5
  done
  size=$(stat -c %s "$work/$impl/sent/$name")
  if [[ -f $work/$impl/got/$name ]] &&
    [[ $(sha256sum <"$work/$impl/sent/$name") == $(sha256sum <"$work/$impl/got/$name") ]]; then
    R[$impl,sha]="match ($((size / 1024)) KiB)"
    echo "   $a → $b file $name ($((size / 1024)) KiB): SHA-256 matches"
  else
    R[$impl,sha]="MISMATCH"
    echo "   $a → $b file $name: received copy missing or different" >&2
    exit 1
  fi

  # 6. one-time invite
  if cli "$a" add "$inv" --name again >/dev/null 2>&1; then
    R[$impl,reuse]="ACCEPTED (bug)"
    echo "   the used invite was accepted a second time" >&2
    exit 1
  fi
  R[$impl,reuse]="refused"
  echo "   reusing the invite is refused"
}

# One 8 MiB random payload, copied into both senders, so the two file transfers are comparable.
head -c 8M /dev/urandom >"$work/payload.bin"
chmod 644 "$work/payload.bin"
run_pair go go-a go-b
run_pair py py-a py-b

echo
for step in base invite add send reply file sha reuse; do
  printf '%s\t%s\t%s\n' "$step" "${R[go,$step]}" "${R[py,$step]}"
done | python3 -c '
import sys
labels = {"base": "CLI baseline (no network)", "invite": "b creates invite", "add": "a redeems invite",
          "send": "a → b message", "reply": "b → a reply", "file": "a → b file (8 MiB)",
          "sha": "file SHA-256", "reuse": "invite used twice"}
rows = [("step", "Go (libp2p)", "Python (raw sockets)"), ("", "", "")]
rows += [(labels[s], g, p) for s, g, p in (l.rstrip("\n").split("\t") for l in sys.stdin)]
w = [max(len(r[i]) for r in rows) + 3 for i in range(3)]
for r in rows:
    if r == ("", "", ""):
        print("".join("-" * (x - 3) + "   " for x in w).rstrip())
    else:
        print("".join(c.ljust(x) for c, x in zip(r, w)).rstrip())
'
echo
echo "Times are wall clock around one CLI call (podman exec + CLI start-up + the operation). Subtract the baseline row"
echo "for the operation itself."

if ((DOWN)); then
  compose down >/dev/null 2>&1
  echo "containers stopped and removed"
fi
