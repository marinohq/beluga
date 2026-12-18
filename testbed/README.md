# Testbed

Containers on one host (Podman by default, `ENGINE=docker` works too) with their own networks and simulated home
routers. Every script builds what it needs, starts fresh containers, prints a table and never shows invites or
addresses in full.

| Script | Profile | What it shows |
|--------|---------|---------------|
| `demo.sh` | default | a Go pair and a Python pair on one LAN: invite, chat both ways, 8 MiB file, one-time invite |
| `nat.sh` | `nat` | the baseline: one node of each implementation behind a home router, with no help to get through it |
| `p3.sh` | `p3` | a contact who relays makes the node behind the router reachable, in Go and in Python |
| `partition.sh` | default | E15: both pairs cut apart while each sends 50 messages, then joined again: every message arrives once, in its sender's order |
| `nearby.sh` | `nearby` | Go and Python on the Bluetooth profile, carried over TCP (`--nearby-tcp`): the one Go↔Python path |
| `bench.sh` | `bench`, `nat2` | the Chapter 4 measurements (below) |
| `mem.sh` | none (host) | memory of a Go and a Python node (resident and peak) idle, with a contact, after 1000 messages and a 256 MiB file; Linux |
| `bluetooth/` | none | the two-laptop Bluetooth test: `preflight.sh`, `run.sh` and a runbook |

## Networks

```
lan_a                         one flat LAN (demo, nearby, bench lan)
home_c 10.89.10.0/24 --[nat-c]--+
                                 +-- wan 11.89.20.0/24 (relays, DERP, public nodes)
home_d 10.89.30.0/24 --[nat-d]--+
```

- The routers (`router/router.sh`) masquerade outbound traffic and drop anything inbound that the home side didn't
  start, including packets addressed to the router itself. That last rule matters for hole punching: an accepted
  stray packet gets a conntrack entry on the very port pair the next outbound punch needs, masquerading then picks
  another port, and the punch fails. Real home routers drop such packets too.
- The wan uses 11.89.20.0/24 on purpose. libp2p only hole-punches with addresses it considers public, so a private
  RFC 1918 "internet" would make every node look like it had no public address at all. The range only exists on this
  bridge.
- Nodes "behind" a router share a host container's network namespace (`home-c`, `home-d`), because the distroless Go
  image cannot set its own default route.

## Node options used here

Every service in `compose.yaml` pins the options it is measured with. The 2026-11-20 defaults pass (ADR 0011) turned
the DHT, relaying for contacts and Python's attaching on, and blinded LAN beacons came on after that, so nodes that
ran without them say `--dht=false`, `--relay off`, `--attach off`, `--lan=false` or `--no-lan`, and the recorded results stay reproducible. These evaluation knobs are left out of
the nodes' `--help` (design rule 6):

| Option | Node | Effect |
|--------|------|--------|
| `--behind-nat` | Go | skip reachability detection; reserve relay slots with contacts at once |
| `--behind-nat`, `--attach on/off` | Python | attach to contacts who relay (on by default since the defaults pass) |
| `--holepunch=false` | Go | DCUtR off, for relay-only runs |
| `--holepunch` / `--no-holepunch` | Python | TCP hole punching for file streams (on by default) |
| `--upnp=false` | Go | no port mapping (the testbed routers have none) |
| `--nearby-tcp ADDR`, `--nearby-advertise HOST:PORT` | Go | the Bluetooth profile over TCP, for containers without radios |
| `--advertise IP:PORT` | Python | the address put in invites, when the container's own address isn't reachable |
| `--auto-accept BYTES` | both | largest incoming file accepted without asking (default 25 MiB, spec §5.3); the LAN pairs use 256 MiB so the 64 MiB bench files don't wait 10 minutes for an answer |

## Benchmarks (`bench.sh`)

```sh
bash testbed/bench.sh all --reps 3        # about 30-40 minutes; lan or nat2 alone also work; --quick for a smoke run
```

- **lan:** Go (`go-a`/`go-b`), Python 3.14 with the GIL (`py-a`/`py-b`) and free-threaded Python 3.14t (`ft-a`/`ft-b`,
  the same Containerfile with `PYTHON=3.14t`). Chat latency, chat throughput with 1-64 concurrent senders, file
  throughput at 1, 16 and 64 MiB, two concurrent 16 MiB files (the per-contact limit; runs before 2026-11-21 used four), and container memory.
- **nat2:** both peers behind their own router. Go with DCUtR hole punching, Go relay-only (`--holepunch=false`), Python
  through a contact relay (`py-relay`, `--no-holepunch`), Python with TCP hole punching for file streams (`py-punch`,
  ADR 0010), and the tailcat baseline (`tc-2` plus the testbed's own `derp`, never
  Tailscale's servers; ADR 0002). Setup time, whether the path became direct and how fast, then latency and
  throughput.

Timings come from `beluga bench` inside the sender container, on open API connections, so CLI start-up is not counted.
Each run writes `results/<stamp>/`: `raw.jsonl` (every measurement), `summary.csv` (`bench_report.py`), `charts/*.svg`
(`bench_charts.py`, static figures for the thesis) and `meta.txt` (host, engine, options).

Caveats: everything shares one host, so absolute numbers say little about real networks. The comparisons between
implementations, and between direct and relayed paths, are the point. Memory is the container's, as the engine reports
it.
