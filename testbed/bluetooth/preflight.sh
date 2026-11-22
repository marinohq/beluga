#!/usr/bin/env bash
# Bluetooth nearby mode: pre-flight checks for one laptop (ADR 0006). Run on both laptops before testbed/bluetooth/run.sh.
#
# Usage: bash testbed/bluetooth/preflight.sh [PEER_MAC] [--channel N]
# Prints PASS / WARN / FAIL per check and exits non-zero on any FAIL. MAC addresses are shown masked.
set -uo pipefail
cd "$(dirname "$0")/../.." || exit 1
PEER="" CH=7
while (($#)); do
  case $1 in
    --channel) CH=$2; shift ;;
    *) PEER=$1 ;;
  esac
  shift
done
fails=0
pass() { printf '  PASS  %s\n' "$*"; }
warn() { printf '  WARN  %s\n' "$*"; }
fail() { printf '  FAIL  %s\n' "$*"; fails=$((fails + 1)); }
mask() { sed -E 's/([0-9A-F]{2}:){4}([0-9A-F]{2}:[0-9A-F]{2})/XX:XX:XX:XX:\2/I'; }

echo "Beluga nearby mode pre-flight (channel $CH)"
if [[ $(uname -s) == Linux ]]; then pass "Linux $(uname -r)"; else fail "not Linux: RFCOMM support here is BlueZ-only"; fi

if command -v bluetoothctl >/dev/null; then pass "bluetoothctl $(bluetoothctl --version 2>/dev/null | awk '{print $2}')"; else fail "bluetoothctl missing (install bluez)"; fi
if systemctl is-active --quiet bluetooth 2>/dev/null; then pass "bluetooth service running"; else fail "bluetooth service not running: sudo systemctl enable --now bluetooth"; fi

if command -v rfkill >/dev/null && rfkill list bluetooth 2>/dev/null | grep -q "blocked: yes"; then
  fail "Bluetooth is rfkill-blocked: rfkill unblock bluetooth"
else
  pass "not rfkill-blocked"
fi

show=$(timeout 5 bluetoothctl show 2>/dev/null || true)
if [[ -z $show ]]; then
  fail "no adapter found by bluetoothctl"
else
  if grep -q "Powered: yes" <<<"$show"; then pass "adapter powered"; else fail "adapter off: bluetoothctl power on"; fi
  if grep -q "Discoverable: yes" <<<"$show"; then
    warn "adapter is discoverable; Beluga never needs that: bluetoothctl discoverable off"
  else
    pass "adapter not discoverable (Beluga dials the address from the invite)"
  fi
fi

if [[ -n $PEER ]]; then
  info=$(timeout 5 bluetoothctl info "$PEER" 2>/dev/null || true)
  if grep -q "Paired: yes" <<<"$info"; then pass "paired with peer $(mask <<<"$PEER")"; else
    warn "not paired with $(mask <<<"$PEER"): bluetoothctl, then 'pair <MAC>' and 'trust <MAC>' (once, on one side)"
  fi
  if grep -q "Trusted: yes" <<<"$info"; then pass "peer trusted"; else warn "peer not trusted: bluetoothctl trust <MAC>"; fi
fi

# Python node: uv, AF_BLUETOOTH in the interpreter it uses, adapter address via ioctl, channel free.
if command -v uv >/dev/null; then
  out=$(cd beluga-py && uv run python - "$CH" 2>&1 <<'PY'
import socket, sys
from beluga.transport import bluetooth
ch = int(sys.argv[1])
if not bluetooth.available():
    print("FAIL this Python has no AF_BLUETOOTH (use a Python built with Bluetooth headers)")
    raise SystemExit
try:
    mac = bluetooth.local_address()
    print("PASS adapter address readable without root (HCIGETDEVINFO)")
except bluetooth.BluetoothError as e:
    print(f"FAIL {e}")
    raise SystemExit
s = socket.socket(socket.AF_BLUETOOTH, socket.SOCK_STREAM, socket.BTPROTO_RFCOMM)
try:
    s.bind((socket.BDADDR_ANY, ch))
    print(f"PASS RFCOMM channel {ch} is free")
except OSError as e:
    print(f"FAIL RFCOMM channel {ch} is taken ({e.strerror}): pick another with --channel")
finally:
    s.close()
PY
  )
  while read -r st msg; do if [[ $st == PASS ]]; then pass "py: $msg"; else fail "py: $msg"; fi; done <<<"$out"
else
  warn "uv not found: the Python node can't run here (curl -LsSf https://astral.sh/uv/install.sh | sh)"
fi

if [[ -x beluga-go/bin/belugad && -x beluga-go/bin/beluga ]]; then pass "Go binaries built (beluga-go/bin)"; else
  warn "Go binaries missing: (cd beluga-go && make build)"
fi

echo
if ((fails)); then echo "$fails check(s) failed: fix them first."; exit 1; fi
echo "Ready. Next: bash testbed/bluetooth/run.sh (see testbed/bluetooth/README.md)."
