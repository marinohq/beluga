#!/usr/bin/env python3
"""Chapter 4 figures from a bench run: results/<stamp>/summary.csv -> results/<stamp>/charts/*.svg.

Standard library only; static SVG for the thesis (print, light surface). Colour follows the entity in every figure,
in fixed categorical order, validated for colour-vision deficiency (dataviz validate_palette.js, light, #ffffff):
Go blue, Python orange, free-threaded Python aqua, tailcat yellow, Go relay-only magenta. Three of them are below
3:1 against white, so every mark carries a visible value label, and summary.csv is the table view.
"""

from __future__ import annotations

import csv
import sys
from html import escape
from pathlib import Path

INK, INK2, GRID, SURFACE = "#1f1f1d", "#5f5e58", "#e7e6e2", "#ffffff"
FONT = "Noto Sans, DejaVu Sans, Helvetica, Arial, sans-serif"
COLOR = {
    "go": "#2a78d6", "go-punch": "#2a78d6", "py-gil": "#eb6834", "py-relay": "#eb6834",
    "py-ft": "#1baf7a", "py-punch": "#1baf7a", "tailcat": "#eda100", "go-relay": "#e87ba4",
}
LABEL = {
    "go": "Go (libp2p)", "py-gil": "Python 3.14 (GIL)", "py-ft": "Python 3.14t (free-threaded)",
    "go-punch": "Go, hole punching", "go-relay": "Go, relay only", "py-relay": "Python, contact relay",
    "py-punch": "Python, hole punching (files)",
    "tailcat": "tailcat (WireGuard + own DERP)",
}
SHORT = {"go": "Go", "py-gil": "Python (GIL)", "py-ft": "Python 3.14t"}
LAN_ORDER = ["go", "py-gil", "py-ft"]
NAT_ORDER = ["go-punch", "go-relay", "py-relay", "py-punch", "tailcat"]


def num(v: str) -> float | None:
    try:
        return float(v)
    except (TypeError, ValueError):
        return None


class Svg:
    def __init__(self, w: int, h: int, title: str, subtitle: str) -> None:
        self.w, self.h, self.parts = w, h, []
        self.text(24, 32, title, size=17, weight=600)
        self.text(24, 54, subtitle, size=12.5, color=INK2)

    def text(self, x: float, y: float, s: str, *, size: float = 12, color: str = INK, anchor: str = "start",
             weight: int = 400) -> None:
        self.parts.append(f'<text x="{x:.1f}" y="{y:.1f}" font-size="{size}" fill="{color}" text-anchor="{anchor}" '
                          f'font-weight="{weight}">{escape(s)}</text>')

    def line(self, x1: float, y1: float, x2: float, y2: float, color: str = GRID, w: float = 1) -> None:
        self.parts.append(f'<line x1="{x1:.1f}" y1="{y1:.1f}" x2="{x2:.1f}" y2="{y2:.1f}" stroke="{color}" '
                          f'stroke-width="{w}"/>')

    def hbar(self, x: float, y: float, w: float, h: float, color: str) -> None:
        """Horizontal bar anchored at x, 4px rounded data end only."""
        r = min(4, w / 2, h / 2)
        if w <= 0:
            return
        self.parts.append(f'<path d="M{x:.1f},{y:.1f} h{w - r:.1f} a{r},{r} 0 0 1 {r},{r} v{h - 2 * r:.1f} '
                          f'a{r},{r} 0 0 1 -{r},{r} h-{w - r:.1f} z" fill="{color}"/>')

    def vbar(self, x: float, base: float, w: float, h: float, color: str) -> None:
        """Vertical bar anchored at the baseline, 4px rounded top only."""
        r = min(4, w / 2, h / 2)
        if h <= 0:
            return
        self.parts.append(f'<path d="M{x:.1f},{base:.1f} v-{h - r:.1f} a{r},{r} 0 0 1 {r},-{r} h{w - 2 * r:.1f} '
                          f'a{r},{r} 0 0 1 {r},{r} v{h - r:.1f} z" fill="{color}"/>')

    def circle(self, x: float, y: float, r: float, color: str) -> None:
        self.parts.append(f'<circle cx="{x:.1f}" cy="{y:.1f}" r="{r}" fill="{color}" stroke="{SURFACE}" '
                          f'stroke-width="2"/>')

    def legend(self, y: float, keys: list[str]) -> None:
        x = 24.0
        for k in keys:
            self.parts.append(f'<rect x="{x:.1f}" y="{y - 9:.1f}" width="10" height="10" rx="2" fill="{COLOR[k]}"/>')
            self.text(x + 15, y, LABEL[k], size=12, color=INK2)
            x += 30 + 6.6 * len(LABEL[k])

    def save(self, path: Path) -> None:
        body = "\n".join(self.parts)
        path.write_text(f'<svg xmlns="http://www.w3.org/2000/svg" width="{self.w}" height="{self.h}" '
                        f'viewBox="0 0 {self.w} {self.h}" font-family="{FONT}">\n'
                        f'<rect width="100%" height="100%" fill="{SURFACE}"/>\n{body}\n</svg>\n')


def nice_max(v: float) -> float:
    """Smallest of 1, 2, 2.5, 4, 5, 8 x 10^k that is at least v."""
    for mag in range(-3, 8):
        for step in (1, 2, 2.5, 4, 5, 8):
            if step * 10**mag >= v:
                return step * 10**mag
    return v


def ticks(top: float) -> list[float]:
    """Round steps (1, 2, 2.5, 5 x 10^k) from 0 to top, at most 6 ticks."""
    for mag in range(-3, 8):
        for step in (1, 2, 2.5, 5):
            st = step * 10**mag
            if top / st <= 5:
                n = int(round(top / st))
                return [st * i for i in range(n + 1)]
    return [0, top]


def fmt(v: float) -> str:
    if v == 0:
        return "0"
    return f"{v:.2f}" if v < 1 else f"{v:.1f}" if v < 10 else f"{v:,.0f}"


def chat_latency(rows: list[dict], out: Path) -> None:
    sel = {r["subject"]: r for r in rows if r["scenario"] == "lan" and r["kind"] == "chat" and r["concurrency"] == "1"}
    keys = [k for k in LAN_ORDER if k in sel]
    if not keys:
        return
    p50 = {k: num(sel[k]["p50_ms"]) or 0 for k in keys}
    p95 = {k: num(sel[k]["p95_ms"]) or 0 for k in keys}
    s = Svg(720, 110 + 52 * len(keys), "Chat message round trip on one LAN",
            "Median (bar) and 95th percentile (whisker), ms, one message at a time, until the peer's acknowledgement")
    x0, x1, top = 220, 640, nice_max(max(p95.values()))
    sc = (x1 - x0) / top
    y = 84
    for t in ticks(top):
        s.line(x0 + t * sc, y - 8, x0 + t * sc, y + 52 * len(keys) - 10)
        s.text(x0 + t * sc, y + 52 * len(keys) + 4, fmt(t), size=11, color=INK2, anchor="middle")
    for k in keys:
        s.text(x0 - 12, y + 17, LABEL[k], anchor="end")
        s.hbar(x0, y + 4, p50[k] * sc, 22, COLOR[k])
        s.line(x0 + p50[k] * sc, y + 15, x0 + p95[k] * sc, y + 15, INK2, 1.5)
        s.line(x0 + p95[k] * sc, y + 9, x0 + p95[k] * sc, y + 21, INK2, 1.5)
        s.text(x0 + p95[k] * sc + 8, y + 19, f"{fmt(p50[k])} ms (p95 {fmt(p95[k])})", size=11.5, color=INK2)
        y += 52
    s.save(out / "chat_latency.svg")


def chat_scaling(rows: list[dict], out: Path) -> None:
    import math

    sel = [r for r in rows if r["scenario"] == "lan" and r["kind"] == "chat" and num(r["ops_per_s"])]
    concs = sorted({int(r["concurrency"]) for r in sel})
    keys = [k for k in LAN_ORDER if any(r["subject"] == k for r in sel)]
    if len(concs) < 2 or not keys:
        return
    s = Svg(720, 420, "Chat messages per second as senders are added",
            "One sender node, concurrent API connections; log scale, each line is one implementation")
    x0, x1, y0, y1 = 80, 520, 330, 90
    vals = [num(r["ops_per_s"]) or 1 for r in sel]
    lo, hi = math.floor(math.log10(min(vals))), math.ceil(math.log10(max(vals)))
    def yv(v: float) -> float:
        return y0 - (y0 - y1) * (math.log10(v) - lo) / (hi - lo)
    for e in range(lo, hi + 1):
        s.line(x0, yv(10**e), x1, yv(10**e))
        s.text(x0 - 10, yv(10**e) + 4, fmt(10.0**e), size=11, color=INK2, anchor="end")
    xs = {c: x0 + (x1 - x0) * i / (len(concs) - 1) for i, c in enumerate(concs)}
    for c, xx in xs.items():
        s.text(xx, y0 + 20, str(c), size=11, color=INK2, anchor="middle")
    s.text((x0 + x1) / 2, y0 + 40, "concurrent senders", size=11.5, color=INK2, anchor="middle")
    s.legend(400, keys)
    ends = []
    for k in keys:
        pts = sorted((int(r["concurrency"]), num(r["ops_per_s"]) or 1) for r in sel if r["subject"] == k)
        path = " ".join(f"{'M' if i == 0 else 'L'}{xs[c]:.1f},{yv(v):.1f}" for i, (c, v) in enumerate(pts))
        s.parts.append(f'<path d="{path}" fill="none" stroke="{COLOR[k]}" stroke-width="2"/>')
        for c, v in pts:
            s.circle(xs[c], yv(v), 4, COLOR[k])
        ends.append([yv(pts[-1][1]) + 4, k, pts[-1][1]])
    ends.sort()
    for i in range(1, len(ends)):  # keep end labels at least 15px apart
        ends[i][0] = max(ends[i][0], ends[i - 1][0] + 15)
    for ylab, k, v in ends:
        s.text(x1 + 12, ylab, f"{SHORT[k]}: {fmt(v)}/s", size=11.5)
    s.save(out / "chat_scaling.svg")


def file_throughput(rows: list[dict], out: Path) -> None:
    sel = [r for r in rows if r["scenario"] == "lan" and r["kind"] == "file" and r["concurrency"] == "1"]
    sizes = sorted({int(r["size_bytes"]) for r in sel})
    keys = [k for k in LAN_ORDER if any(r["subject"] == k for r in sel)]
    if not sizes or not keys:
        return
    val = {(r["subject"], int(r["size_bytes"])): num(r["mib_per_s"]) or 0 for r in sel}
    s = Svg(720, 400, "File transfer throughput on one LAN",
            "MiB/s, one file at a time: hash, offer, 8 chunk requests in flight, verify BLAKE3 at the end")
    x0, x1, y0, y1 = 70, 690, 320, 90
    top = nice_max(max(val.values()))
    for t in ticks(top):
        yy = y0 - (y0 - y1) * t / top
        s.line(x0, yy, x1, yy)
        s.text(x0 - 10, yy + 4, fmt(t), size=11, color=INK2, anchor="end")
    gw = (x1 - x0) / len(sizes)
    bw = min(56, (gw - 40) / len(keys) - 2)
    for i, sz in enumerate(sizes):
        gx = x0 + gw * i + (gw - (bw + 2) * len(keys)) / 2
        for j, k in enumerate(keys):
            v = val.get((k, sz), 0)
            h = (y0 - y1) * v / top
            s.vbar(gx + j * (bw + 2), y0, bw, h, COLOR[k])
            s.text(gx + j * (bw + 2) + bw / 2, y0 - h - 6, fmt(v), size=11, anchor="middle")
        s.text(x0 + gw * i + gw / 2, y0 + 20, f"{sz >> 20} MiB" if sz >= 1 << 20 else f"{sz >> 10} KiB",
               size=11.5, color=INK2, anchor="middle")
    s.legend(372, keys)
    s.save(out / "file_throughput.svg")


def nat2(rows: list[dict], out: Path) -> None:
    files = {r["subject"]: num(r["mib_per_s"]) or 0 for r in rows
             if r["scenario"] == "nat2" and r["kind"] == "file" and r["concurrency"] == "1"}
    paths = {r["subject"]: r for r in rows if r["scenario"] == "nat2" and r["kind"] == "path"}
    keys = [k for k in NAT_ORDER if k in files]
    if not keys:
        return
    s = Svg(720, 110 + 52 * len(keys), "Both peers behind their own home router",
            "Throughput of a 16 MiB transfer, MiB/s, and the path the connection ended up on")
    x0, x1, top = 230, 600, nice_max(max(files.values()))
    sc = (x1 - x0) / top
    y = 84
    for t in ticks(top):
        s.line(x0 + t * sc, y - 8, x0 + t * sc, y + 52 * len(keys) - 10)
        s.text(x0 + t * sc, y + 52 * len(keys) + 4, fmt(t), size=11, color=INK2, anchor="middle")
    for k in keys:
        rate = num(paths.get(k, {}).get("direct_rate", "")) or 0
        how = f"direct in {rate:.0%} of runs" if rate >= 0.5 else f"relayed in {1 - rate:.0%} of runs"
        s.text(x0 - 12, y + 17, LABEL[k], anchor="end")
        s.hbar(x0, y + 4, files[k] * sc, 22, COLOR[k])
        s.text(x0 + files[k] * sc + 8, y + 19, f"{fmt(files[k])} MiB/s, {how}", size=11.5, color=INK2)
        y += 52
    s.save(out / "nat2_throughput.svg")


def memory(rows: list[dict], out: Path) -> None:
    sel = [r for r in rows if r["scenario"] == "lan" and r["kind"] == "mem" and num(r["mem_mib_median"])]
    keys = [k for k in LAN_ORDER if any(r["subject"] == k for r in sel)]
    if not keys:
        return
    def m(k: str, phase: str) -> float:
        vals = [num(r["mem_mib_median"]) or 0 for r in sel if r["subject"] == k and r["phase"] == phase]
        return max(vals) if vals else 0
    s = Svg(720, 110 + 52 * len(keys), "Node memory, idle and after the file transfers",
            "Container memory of the busier node of each pair, MiB (left dot idle, right dot after 64 MiB files)")
    x0, x1 = 220, 600
    top = nice_max(max(max(m(k, "idle"), m(k, "after-files")) for k in keys))
    sc = (x1 - x0) / top
    y = 84
    for t in ticks(top):
        s.line(x0 + t * sc, y - 8, x0 + t * sc, y + 52 * len(keys) - 10)
        s.text(x0 + t * sc, y + 52 * len(keys) + 4, fmt(t), size=11, color=INK2, anchor="middle")
    for k in keys:
        a, b = m(k, "idle"), m(k, "after-files")
        s.text(x0 - 12, y + 19, LABEL[k], anchor="end")
        s.line(x0 + a * sc, y + 15, x0 + b * sc, y + 15, COLOR[k], 2)
        s.circle(x0 + a * sc, y + 15, 5, COLOR[k])
        s.circle(x0 + b * sc, y + 15, 5, COLOR[k])
        s.text(x0 + max(a, b) * sc + 12, y + 19, f"{fmt(a)} → {fmt(b)} MiB", size=11.5, color=INK2)
        y += 52
    s.save(out / "memory.svg")


def main(run: Path) -> int:
    rows = list(csv.DictReader((run / "summary.csv").open()))
    out = run / "charts"
    out.mkdir(exist_ok=True)
    for f in (chat_latency, chat_scaling, file_throughput, nat2, memory):
        f(rows, out)
    print("\n".join(str(p) for p in sorted(out.glob("*.svg"))))
    return 0


if __name__ == "__main__":
    raise SystemExit(main(Path(sys.argv[1])))
