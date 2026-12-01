# /// script
# requires-python = ">=3.11"
# dependencies = []
# ///
"""Draws the chat wallpapers (assets/brand/wallpapers/*.svg): small seamless tiles of round-capped marker lines, in the
style of Balu's brand sheet. Original drawings from a few lines of geometry and a fixed seed, so they can be redrawn.

    uv run --script assets/tools/draw_wallpapers.py [assets/brand/wallpapers]
"""

import math
import random
import sys
from pathlib import Path

TAU = math.tau


def n(v: float) -> str:
    return f"{v:.1f}".rstrip("0").rstrip(".")


def smooth(pts: list[tuple[float, float]], closed: bool = False) -> str:
    """A Catmull-Rom curve through pts as cubic Béziers."""
    m = len(pts)
    at = (lambda i: pts[i % m]) if closed else (lambda i: pts[max(0, min(m - 1, i))])
    d = [f"M{n(pts[0][0])} {n(pts[0][1])}C"]
    for i in range(m if closed else m - 1):
        p0, p1, p2, p3 = at(i - 1), at(i), at(i + 1), at(i + 2)
        c = (p1[0] + (p2[0] - p0[0]) / 6, p1[1] + (p2[1] - p0[1]) / 6, p2[0] - (p3[0] - p1[0]) / 6, p2[1] - (p3[1] - p1[1]) / 6, *p2)
        d.append(" ".join(n(v) for v in c))
    return d[0] + " ".join(d[1:]) + ("Z" if closed else "")


def arc(x: float, y: float, r: float, a0: float, a1: float, rnd: random.Random, steps: int = 4) -> str:
    """A slightly uneven arc, as a hand draws it."""
    return smooth([
        (x + (r + rnd.uniform(-0.3, 0.3)) * math.cos(a), y + (r + rnd.uniform(-0.3, 0.3)) * math.sin(a))
        for a in (a0 + (a1 - a0) * i / steps for i in range(steps + 1))
    ])


def signals(rnd: random.Random) -> list[str]:
    """The signal arcs of Balu and the wordmark."""
    out = []
    for x, y, turn, s in ((34, 40, -0.9, 1), (118, 28, 0.5, 0.8), (78, 92, -2.4, 0.9), (136, 118, -0.5, 1), (30, 132, 0.9, 0.75)):
        for r in (7, 13, 19):
            out.append(arc(x, y, r * s, turn - 0.62, turn + 0.62, rnd))
    return out


def bubbles(rnd: random.Random) -> list[str]:
    """Rising air: rings with a short highlight."""
    out = []
    for x, y, r in ((28, 30, 10), (52, 52, 5), (104, 24, 6), (132, 60, 12), (84, 96, 8), (34, 112, 7), (60, 136, 4), (124, 132, 9), (104, 148, 3.5)):
        out.append(smooth([(x + (r + rnd.uniform(-0.04, 0.04) * r) * math.cos(a), y + (r + rnd.uniform(-0.04, 0.04) * r) * math.sin(a)) for a in (TAU * i / 8 for i in range(8))], closed=True))
        if r > 6:
            out.append(arc(x, y, r * 0.58, math.pi * 1.05, math.pi * 1.45, rnd, 3))
    return out


def waves(rnd: random.Random) -> list[str]:
    """Small swells, like the ~ of Belu Hand."""
    out = []
    for row in range(4):
        for k in range(2):
            x = 14 + k * 80 + (40 if row % 2 else 0)
            y = 20 + row * 40 + rnd.uniform(-1.5, 1.5)
            w = 44 + rnd.uniform(-4, 4)
            pts = [(x + w * t, y - 5.5 * math.sin(TAU * t) + rnd.uniform(-0.4, 0.4)) for t in (i / 6 for i in range(7))]
            # A swell that crosses the tile's edge is drawn at both edges.
            out.extend(smooth([(px - off, py) for px, py in pts]) for off in ((0, 160) if x + w > 158 else (0,)))
    return out


def depths(rnd: random.Random) -> list[str]:
    """Depth contours of a sea chart: a wide tile, and no two lines alike, so the repeat doesn't show as rows."""
    w, h = TILES["depths"][1]
    lines, steps = 6, 18
    waves = [(1, rnd.uniform(0, TAU), 11), (2, rnd.uniform(0, TAU), 6), (3, rnd.uniform(0, TAU), 3.5)]
    out = []
    for k in range(lines):
        drift = TAU * k / lines
        own = [(f, p + math.sin(drift + f) * 1.4, a * (1 + 0.45 * math.sin(drift * f + p))) for f, p, a in waves]
        base = h * (k + 0.5) / lines + rnd.uniform(-3, 3)
        out.append(smooth([
            (w * i / steps, base + sum(a * math.sin(f * TAU * i / steps + p) for f, p, a in own)) for i in range(-1, steps + 2)
        ]))
    return out


def chart(rnd: random.Random) -> list[str]:
    """Drafting paper: a grid with small register crosses."""
    size, cell = 160, 40
    out = []
    for i in range(size // cell):
        c = cell * i + cell / 2
        out.append(f"M0 {n(c)}C53 {n(c + rnd.uniform(-0.8, 0.8))} 107 {n(c + rnd.uniform(-0.8, 0.8))} 160 {n(c)}")
        out.append(f"M{n(c)} 0C{n(c + rnd.uniform(-0.8, 0.8))} 53 {n(c + rnd.uniform(-0.8, 0.8))} 107 {n(c)} 160")
    for x, y in ((40, 40), (120, 40), (80, 80), (40, 120), (120, 120)):
        out.append(f"M{n(x - 4)} {n(y)}H{n(x + 4)}M{n(x)} {n(y - 4)}V{n(y + 4)}")
    return out


def carved(rnd: random.Random) -> list[str]:
    """Gouge marks of a block print, few and calm, that follow a swirl."""
    size, cells = 240, 7
    step = size / cells
    out = []
    for j in range(cells):
        for i in range(cells):
            x = (i + 0.5 + 0.5 * math.sin(TAU * j / cells)) * step % size + rnd.uniform(-4, 4)
            y = (j + 0.5) * step + rnd.uniform(-4, 4)
            a = 0.9 * math.sin(TAU * x / size) + 0.9 * math.cos(TAU * y / size) + 0.3
            h = step * rnd.uniform(0.2, 0.3)
            dx, dy = h * math.cos(a), h * math.sin(a)
            bend = rnd.uniform(1, 2)
            x = min(max(x, abs(dx) + 2), size - abs(dx) - 2)
            y = min(max(y, abs(dy) + 3), size - abs(dy) - 3)
            out.append(f"M{n(x - dx)} {n(y - dy)}Q{n(x - dy / h * bend)} {n(y + dx / h * bend)} {n(x + dx)} {n(y + dy)}")
    return out


# name: (how to draw it, (width, height), line width)
TILES = {
    "signals": (signals, (160, 160), 2.2),
    "bubbles": (bubbles, (160, 160), 2),
    "waves": (waves, (160, 160), 2.2),
    "depths": (depths, (400, 252), 1.8),
    "chart": (chart, (160, 160), 1.2),
    "carved": (carved, (240, 240), 1.7),
}


def main() -> None:
    out = Path(sys.argv[1] if len(sys.argv) > 1 else "assets/brand/wallpapers")
    for name, (draw, (w, h), width) in TILES.items():
        paths = draw(random.Random(name))
        body = "".join(f'  <path d="{d}"/>\n' for d in paths)
        (out / f"{name}.svg").write_text(
            f'<svg xmlns="http://www.w3.org/2000/svg" width="{w}" height="{h}" viewBox="0 0 {w} {h}" fill="none" '
            f'stroke="currentColor" stroke-width="{width}" stroke-linecap="round" stroke-linejoin="round">\n{body}</svg>\n'
        )


if __name__ == "__main__":
    main()
