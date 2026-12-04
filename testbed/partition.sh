#!/usr/bin/env bash
# Beluga testbed, E15: a network partition and its healing, on the Go pair and on the Python pair.
#   1. a and b become contacts            4. after the partition, b joins the LAN again, with the same address
#   2. b leaves the LAN (network cut)     5. both outboxes drain: every message arrives once
#   3. each sends N messages to the other 6. the receiver's order is compared with the sender's
# Both nodes keep running the whole time, so this is a partition, not one side being offline. Nothing else helps
# them find each other again (LAN beacons, the DHT and relays are off, as in the default profile): the outbox alone
# must deliver. It answers whether arrival order is good enough or the protocol needs a logical clock (Lamport) for
# the order of a conversation (protocol 0.3).
#
# Usage: bash testbed/partition.sh [--no-build] [--down] [-n N] [--cut SECONDS]   (N default 50, cut default 20)
# ENGINE=docker to use Docker. Output never shows invites or addresses in full (docs/development.md).
set -euo pipefail
cd "$(dirname "$0")"

ENGINE=${ENGINE:-podman}
BUILD=1 DOWN=0 N=50 CUT=20
while (($#)); do
  case $1 in
    --no-build) BUILD=0 ;;
    --down) DOWN=1 ;;
    -n) N=$2; shift ;;
    --cut) CUT=$2; shift ;;
    *) echo "unknown option: $1" >&2; exit 2 ;;
  esac
  shift
done

NET=beluga-testbed_lan_a
compose() { "$ENGINE" compose -f compose.yaml "$@"; }
cli() { local c=$1; shift; timeout 120 "$ENGINE" exec "$c" beluga --data /tmp/beluga "$@"; }
field() { python3 -c 'import json,sys; print(json.load(sys.stdin)[sys.argv[1]])' "$1"; }
now_ms() { date +%s%3N; }
ip_of() { "$ENGINE" inspect -f "{{(index .NetworkSettings.Networks \"$NET\").IPAddress}}" "$1"; }

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

echo "starting fresh go-a, go-b, py-a, py-b$( ((BUILD)) && echo " (building images first)")…"
up=(up -d --force-recreate go-a go-b py-a py-b)
((BUILD)) && up+=(--build)
compose "${up[@]}" >"$work/up.log" 2>&1 || { cat "$work/up.log"; exit 1; }
for c in go-a go-b py-a py-b; do
  for _ in $(seq 60); do cli "$c" info >/dev/null 2>&1 && break; sleep 1; done
done

declare -A R

# history <container> <contact>: the conversation as "<dir> <state> <text>" lines, in the node's (arrival) order
history() {
  cli "$1" --json history "$2" | python3 -c '
import json, sys
for m in json.load(sys.stdin)["messages"]:
    print("out" if m["outgoing"] else "in", m["state"], m["text"])'
}

run_pair() { # run_pair <impl> <a> <b>
  local impl=$1 a=$2 b=$3 inv a_short ip t0 t i
  echo
  echo "── $impl: $a ↔ $b, $N messages each way, cut for at least ${CUT}s"
  inv=$(cli "$b" invite --ttl 600)
  cli "$a" add "$inv" --name "$b" >/dev/null
  a_short=$(cli "$a" --json info | field short)
  cli "$a" send "$b" "before" >/dev/null # a stream has worked once: the addresses are known on both sides

  ip=$(ip_of "$b")
  "$ENGINE" network disconnect "$NET" "$b"
  echo "   $b is off the LAN; sending…"
  t0=$(now_ms)
  for i in $(seq -w 1 "$N"); do # interleaved, one at a time: the send order is known exactly
    cli "$a" send "$b" "a$i" >/dev/null 2>&1 || true
    cli "$b" send "$a_short" "b$i" >/dev/null 2>&1 || true
  done
  R[$impl,send]="$((($(now_ms) - t0) / 1000)) s for $((2 * N)) sends"
  t=$(((CUT * 1000 - ($(now_ms) - t0)) / 1000))
  ((t > 0)) && sleep "$t"
  R[$impl,cut]="$((($(now_ms) - t0) / 1000)) s"
  "$ENGINE" network connect --ip "$ip" "$NET" "$b"
  t0=$(now_ms)
  echo "   $b is back; waiting for both outboxes to drain…"
  local ab="" ba=""
  for _ in $(seq 300); do
    history "$a" "$b" >"$work/$impl.a" 2>/dev/null || true
    history "$b" "$a_short" >"$work/$impl.b" 2>/dev/null || true
    [[ -z $ab && $(grep -c '^in ' "$work/$impl.b") -ge $((N + 1)) ]] && ab="$((($(now_ms) - t0) / 1000)) s"
    [[ -z $ba && $(grep -c '^in ' "$work/$impl.a") -ge $N ]] && ba="$((($(now_ms) - t0) / 1000)) s"
    [[ -n $ab && -n $ba ]] && break
    sleep 1
  done
  R[$impl,heal]="a→b ${ab:-not in 300 s}, b→a ${ba:-not in 300 s}"
  python3 - "$N" "$work/$impl.a" "$work/$impl.b" >"$work/$impl.check" <<'EOF'
import sys
n = int(sys.argv[1])
def lines(p):
    return [l.rstrip("\n").split(" ", 2) for l in open(p)]
a, b = lines(sys.argv[2]), lines(sys.argv[3])
def got(side, prefix):
    return [t for d, _, t in side if d == "in" and t.startswith(prefix) and t != "before"]
def inversions(seq):
    nums = [int(t[1:]) for t in seq]
    return sum(1 for i in range(len(nums)) for j in range(i + 1, len(nums)) if nums[i] > nums[j])
recv_b, recv_a = got(b, "a"), got(a, "b")
dup = sum(len(r) - len(set(r)) for r in (recv_a, recv_b))
missing = 2 * n - len(set(recv_a)) - len(set(recv_b))
# Where the other side's messages fall among one's own: the interleaving a reader sees.
own_then_theirs = sum(1 for (d1, _, _), (d2, _, _) in zip(a, a[1:]) if d1 != d2)
print(f"missing={missing} duplicates={dup} inversions={inversions(recv_a) + inversions(recv_b)} switches_a={own_then_theirs}")
EOF
  R[$impl,check]=$(cat "$work/$impl.check")
  echo "   ${R[$impl,check]}"
}

run_pair go go-a go-b
run_pair py py-a py-b

echo
printf '%-26s %-34s %s\n' "" "Go (libp2p)" "Python (raw sockets)"
for k in send cut heal check; do
  case $k in send) l="sending during the cut" ;; cut) l="cut lasted" ;; heal) l="all delivered after heal" ;; check) l="result" ;; esac
  printf '%-26s %-34s %s\n' "$l" "${R[go,$k]}" "${R[py,$k]}"
done
echo
echo "inversions: pairs received in the opposite order to the one they were sent in (0 = sender order kept)."
echo "switches_a: how often a's history alternates between its own and b's messages; sent interleaved, the clocks"
echo "of a conversation would show $((2 * N - 1)), arrival order after a partition shows far fewer (one block each)."

if ((DOWN)); then
  compose down >/dev/null 2>&1
  echo "containers stopped and removed"
fi
