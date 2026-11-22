# Bluetooth nearby mode: the two-laptop test

Containers have no radios, so this part of the evaluation runs on two Linux laptops with BlueZ. The protocol is
already checked without radios. Go matches Python's transcript vectors byte for byte, and `testbed/nearby.sh` runs a Go
and a Python node against each other over the same profile on TCP. What is left is the radio: RFCOMM sockets, pairing,
range and throughput.

## Before the session (each laptop)

1. Get the repository and build both nodes:
   ```sh
   (cd beluga-go && make build)      # beluga-go/bin/belugad and beluga
   (cd beluga-py && uv sync)         # beluga-py/.venv
   ```
2. Pair the laptops once, from either side:
   ```sh
   bluetoothctl
   [bluetooth]# scan on              # only for pairing; Beluga itself never scans or becomes discoverable
   [bluetooth]# pair AA:BB:CC:DD:EE:FF
   [bluetooth]# trust AA:BB:CC:DD:EE:FF
   [bluetooth]# scan off
   [bluetooth]# discoverable off
   ```
3. Run the checks, with the other laptop's address:
   ```sh
   bash testbed/bluetooth/preflight.sh AA:BB:CC:DD:EE:FF
   ```
   Every line should say PASS. If channel 7 is taken, add `--channel N` here and below.

## The test

Run four pairs: Go to Go, Python to Python, then the interop pairs Go to Python and Python to Go. For each pair:

| Laptop A (serves) | Laptop B (connects and measures) |
|-------------------|----------------------------------|
| `bash testbed/bluetooth/run.sh serve --impl go` | copy `bt-invite.txt` from A (USB stick, `scp` before Wi-Fi goes off, or retype it) |
| | turn Wi-Fi off on both laptops |
| | `PEER_IMPL=go bash testbed/bluetooth/run.sh client --impl py --invite bt-invite.txt` |
| `bash testbed/bluetooth/run.sh stop` | `bash testbed/bluetooth/run.sh stop` |

The nodes listen on loopback only, so Bluetooth is the only way between the laptops even with Wi-Fi on. The client
adds the contact, sends a message, then measures chat latency (200 messages) and file transfers (64 KiB and 1 MiB,
five of each). Results go to `testbed/results/bt-<stamp>/` (`raw.jsonl`, `summary.csv`, `meta.txt`), in the same
format as `testbed/bench.sh`, so Chapter 4 can put them in the same tables.

Also worth noting for Chapter 4: the distance (same desk, 5 m, through a wall), and whether the transfer survives
walking out of range and back.

## If something fails

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| `no bt: hint` when serving | `--nearby` failed to listen | `cat $XDG_RUNTIME_DIR/beluga-bt-<impl>/node.log`; run the preflight |
| `Host is down` / `No route to host` | out of range, or the other adapter is off | move closer; `bluetoothctl show` on the other laptop |
| `Connection refused` | nothing listening on that channel | start `serve` first; same `--channel` on both sides |
| `Permission denied` / `Connection reset` right after connecting | pairing or security policy | pair and trust again; remove and re-pair if keys changed |
| `File descriptor in bad state` (Python) | an old build | fixed in `beluga/transport/bluetooth.py` (no second `listen()`); `uv sync` |
| the Python preflight says no AF_BLUETOOTH | an interpreter built without Bluetooth headers | use the system Python 3.14 (`uv venv --python /usr/bin/python3.14`) |

Address hints show up in invites and in `info`. Treat them like phone numbers: the Bluetooth address is a fixed hardware
ID (PRIVACY.md).
