#!/usr/bin/env bash
# Memory of a running node (Linux, on this host, no containers): how much a Go and a Python node keep in RAM
# (resident set, VmRSS) and the most they ever held (VmHWM), at each step of ordinary use:
#   idle      started, no contacts, after SETTLE seconds
#   contact   one contact added (invite, redeem)
#   chat      after CHAT_N messages received (beluga bench chat)
#   file      after one FILE_MIB MiB file received (beluga bench file): the peak shows whether a file is streamed
# Each pair is one implementation (Go and Python share the app protocol, not the transport). The receiver is
# measured, and the sender after the file. Prints a table and writes testbed/results/mem-<time>/mem.csv.
#   testbed/mem.sh [go] [py]         CHAT_N=1000 FILE_MIB=256 SETTLE=5 to change the sizes
# POSIX sh code (shellcheck checks testbed scripts as Bash); the numbers are for Ch.4 and for regressions.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
repo=$(dirname "$here")
CHAT_N=${CHAT_N:-1000}
FILE_MIB=${FILE_MIB:-256}
SETTLE=${SETTLE:-5}
[ "$(uname -s)" = Linux ] || { echo "mem.sh reads /proc: Linux only" >&2; exit 2; }
[ $# -gt 0 ] || set -- go py

tmp=$(mktemp -d "${TMPDIR:-/tmp}/bgmem.XXXX")
pids=""
# shellcheck disable=SC2329 # called by the trap
cleanup() {
  for p in $pids; do kill "$p" 2>/dev/null || true; done
  wait 2>/dev/null || true
  command rm -rf "$tmp"
}
trap cleanup EXIT
export BELUGA_KEYRING=off # never the keyring of whoever runs this
export BELUGA_PASSPHRASE="mem.sh passphrase, not a secret"
out="$here/results/mem-$(date +%Y%m%d-%H%M%S)"
mkdir -p "$out"
echo "impl,stage,role,rss_kib,hwm_kib" >"$out/mem.csv"

echo "building belugad and beluga; syncing the Python node…"
(cd "$repo/beluga-go" && go build -trimpath -o "$tmp/bin/" ./cmd/belugad ./cmd/beluga)
(cd "$repo/beluga-py" && uv sync --locked --quiet)
pybin="$repo/beluga-py/.venv/bin/beluga" # the entry point itself: the measured process is Python, not uv

cli() { # cli IMPL DIR ARGS...
  i_=$1 d_=$2; shift 2
  if [ "$i_" = go ]; then "$tmp/bin/beluga" --data "$d_" "$@"; else "$pybin" --data "$d_" "$@"; fi
}
retry() { # retry N CMD...: up to N tries, 0.2 s apart
  n_=$1; shift
  while [ "$n_" -gt 0 ]; do "$@" && return 0; n_=$((n_ - 1)); sleep 0.2; done
  return 1
}
start() { # start IMPL WHO: sets node_pid
  d_="$tmp/$1-$2"; mkdir -p "$d_"
  if [ "$1" = go ]; then
    "$tmp/bin/belugad" --data "$d_" --listen /ip4/127.0.0.1/tcp/0 --lan=false --dht=false --upnp=false \
      --onion=false --auto-accept $((FILE_MIB * 2 << 20)) 2>"$d_.log" &
  else
    "$pybin" --data "$d_" run --listen 127.0.0.1:0 --no-lan --auto-accept $((FILE_MIB * 2 << 20)) 2>"$d_.log" &
  fi
  node_pid=$!; pids="$pids $node_pid"
  retry 100 test -S "$d_/api.sock" || { echo "$1 $2 did not start; its log:" >&2; tail -n 20 "$d_.log" >&2; exit 1; }
  retry 50 cli "$1" "$d_" info >/dev/null 2>&1
}
kib() { awk -v k="$2" '$1 == k":" { print $2 }' "/proc/$1/status"; } # kib PID VmRSS|VmHWM
record() { # record IMPL STAGE ROLE PID
  r_=$(kib "$4" VmRSS) h_=$(kib "$4" VmHWM)
  echo "$1,$2,$3,$r_,$h_" >>"$out/mem.csv"
  printf '%-3s %-8s %-9s %8s MiB now %8s MiB peak\n' "$1" "$2" "$3" "$((r_ / 1024))" "$((h_ / 1024))"
}

for impl in "$@"; do
  case $impl in go | py) ;; *) echo "unknown implementation $impl" >&2; exit 2 ;; esac
  echo "== $impl"
  start "$impl" a; a_pid=$node_pid
  start "$impl" b; b_pid=$node_pid
  sleep "$SETTLE"
  record "$impl" idle receiver "$a_pid"
  uri=$(cli "$impl" "$tmp/$impl-a" invite | grep -o 'beluga://invite/[^ ]*' | head -n 1)
  cli "$impl" "$tmp/$impl-b" add "$uri" --name a >/dev/null
  sleep "$SETTLE"
  record "$impl" contact receiver "$a_pid"
  cli "$impl" "$tmp/$impl-b" bench chat a --count "$CHAT_N" >"$out/$impl-chat.json"
  sleep 1
  record "$impl" chat receiver "$a_pid"
  cli "$impl" "$tmp/$impl-b" bench file a --count 1 --size $((FILE_MIB << 20)) >"$out/$impl-file.json"
  sleep 1
  record "$impl" file receiver "$a_pid"
  record "$impl" file sender "$b_pid"
  kill "$a_pid" "$b_pid" 2>/dev/null || true
  wait "$a_pid" "$b_pid" 2>/dev/null || true
done
echo "written: ${out#"$repo"/}/mem.csv"
