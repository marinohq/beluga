#!/usr/bin/env python3
"""Summarise a testbed/bench.sh run: results/<stamp>/raw.jsonl -> summary.csv, plus a table on stdout.

Standard library only. Percentiles are nearest-rank over every sample of every repetition; throughput for one
transfer at a time is size / median duration, and for concurrent transfers total bytes / wall time.
"""

from __future__ import annotations

import csv
import json
import statistics
import sys
from collections import defaultdict
from pathlib import Path

MIB = 1 << 20


def pct(xs: list[float], p: float) -> float:
    xs = sorted(xs)
    return xs[min(len(xs) - 1, max(0, round(p / 100 * len(xs)) - 1))]


def fmt(v: object) -> str:
    if v is None or v == "":
        return ""
    if isinstance(v, float):
        return f"{v:.3f}" if abs(v) < 10 else f"{v:.1f}"
    return str(v)


def main(run: Path) -> int:
    lines = [json.loads(line) for line in (run / "raw.jsonl").read_text().splitlines() if line.strip()]
    groups: dict[tuple, list[dict]] = defaultdict(list)
    for d in lines:
        key = (d["scenario"], d["subject"], d["kind"], d.get("concurrency", ""), d.get("size", ""),
               d.get("phase", ""), d.get("container", ""))
        groups[key].append(d)

    rows = []
    for (scen, subj, kind, conc, size, phase, cont), ds in sorted(groups.items(), key=lambda kv: str(kv[0])):
        row = {"scenario": scen, "subject": subj, "kind": kind, "concurrency": conc, "size_bytes": size,
               "phase": phase, "container": cont, "reps": len({d["rep"] for d in ds})}
        if kind == "mem":
            vals = [d["mem_mib"] for d in ds if d.get("mem_mib") is not None]
            row["mem_mib_median"] = statistics.median(vals) if vals else None
        elif kind == "path":
            ok = [d for d in ds if d.get("setup_ms", -1) >= 0]
            row["setup_ms_median"] = statistics.median(d["setup_ms"] for d in ok) if ok else None
            row["connected_rate"] = len(ok) / len(ds)
            row["direct_rate"] = sum(1 for d in ds if d.get("direct")) / len(ds)
            td = [d["to_direct_ms"] for d in ds if d.get("to_direct_ms") is not None]
            row["to_direct_ms_median"] = statistics.median(td) if td else None
        else:
            xs = [x for d in ds for x in d["samples_ms"]]
            row["errors"] = sum(d.get("errors", 0) for d in ds)
            row["samples"] = len(xs)
            if xs:
                row.update(p50_ms=pct(xs, 50), p95_ms=pct(xs, 95), p99_ms=pct(xs, 99), mean_ms=statistics.fmean(xs))
            walls = [d["wall_ms"] for d in ds if d.get("wall_ms")]
            if kind == "chat" and walls:
                row["ops_per_s"] = statistics.median(d["count"] / (d["wall_ms"] / 1000) for d in ds if d.get("wall_ms"))
            if kind == "file" and xs and size:
                if int(conc or 1) == 1:
                    row["mib_per_s"] = (int(size) / MIB) / (pct(xs, 50) / 1000)
                else:
                    row["mib_per_s"] = statistics.median(
                        (d["count"] - d.get("errors", 0)) * int(size) / MIB / (d["wall_ms"] / 1000) for d in ds)
        rows.append(row)

    cols = ["scenario", "subject", "kind", "concurrency", "size_bytes", "phase", "container", "reps", "samples",
            "errors", "p50_ms", "p95_ms", "p99_ms", "mean_ms", "ops_per_s", "mib_per_s", "setup_ms_median",
            "connected_rate", "direct_rate", "to_direct_ms_median", "mem_mib_median"]
    with (run / "summary.csv").open("w", newline="") as f:
        w = csv.DictWriter(f, fieldnames=cols)
        w.writeheader()
        for r in rows:
            w.writerow({c: fmt(r.get(c)) for c in cols})

    def show(title: str, keep, cols_: list[str]) -> None:
        sel = [r for r in rows if keep(r)]
        if not sel:
            return
        print(f"\n{title}")
        table = [cols_] + [[fmt(r.get(c)) for c in cols_] for r in sel]
        width = [max(len(t[i]) for t in table) for i in range(len(cols_))]
        for i, t in enumerate(table):
            print("  " + "  ".join(v.ljust(width[j]) for j, v in enumerate(t)))
            if i == 0:
                print("  " + "  ".join("-" * x for x in width))

    show("Chat (latency per message, ms)", lambda r: r["kind"] == "chat",
         ["scenario", "subject", "concurrency", "samples", "p50_ms", "p95_ms", "p99_ms", "ops_per_s", "errors"])
    show("Files", lambda r: r["kind"] == "file",
         ["scenario", "subject", "concurrency", "size_bytes", "samples", "p50_ms", "mib_per_s", "errors"])
    show("Paths across two NATs", lambda r: r["kind"] == "path",
         ["subject", "reps", "connected_rate", "setup_ms_median", "direct_rate", "to_direct_ms_median"])
    show("Memory (MiB)", lambda r: r["kind"] == "mem", ["subject", "phase", "container", "mem_mib_median"])
    print(f"\nsummary: {run / 'summary.csv'}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main(Path(sys.argv[1])))
