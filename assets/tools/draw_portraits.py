# /// script
# requires-python = ">=3.11"
# dependencies = []
# ///
"""Draws the app icon (assets/brand/app-icon.svg) and the contact portraits (assets/brand/portraits/*.svg): Balu cropped
for a small square or circle. The bodies come from our own emotes (assets/emotes), with a heavier outline so they still
read at 40 px; the props are drawn here in the same line.

    uv run --script assets/tools/draw_portraits.py [assets]
"""

import math
import re
import sys
from pathlib import Path

INK, WHITE, GOLD, BLUE, WATER = "#1f2a3c", "#efffff", "#f2c14e", "#3982f5", "#3475d9"
LINE = 2.4  # of 100: the width of an outline drawn here
BOLD = 1.1  # added around the traced outlines

Shape = dict[str, str]


def n(v: float) -> str:
    return f"{v:.1f}".rstrip("0").rstrip(".") if abs(v) >= 0.05 else "0"


def shape(d: str, fill: str = "none", stroke: str = "", width: float = LINE, evenodd: bool = False) -> Shape:
    s = {"d": d, "fill": fill}
    if evenodd:
        s["fill-rule"] = "evenodd"
    if stroke:
        s |= {"stroke": stroke, "stroke-width": n(width)}
    return s


def ellipse(cx: float, cy: float, rx: float, ry: float, turn: float = 0) -> str:
    """A closed path of four Béziers."""
    k, t = 0.5523, math.radians(turn)
    at = lambda x, y: f"{cx + rx * x * math.cos(t) - ry * y * math.sin(t):.2f} {cy + rx * x * math.sin(t) + ry * y * math.cos(t):.2f}"
    parts = [f"M {at(1, 0)}"]
    for a, b, c in (((1, k), (k, 1), (0, 1)), ((-k, 1), (-1, k), (-1, 0)), ((-1, -k), (-k, -1), (0, -1)), ((k, -1), (1, -k), (1, 0))):
        parts.append(f"C {at(*a)} {at(*b)} {at(*c)}")
    return " ".join(parts) + " Z"


def emote(root: Path, name: str, keep: range) -> list[Shape]:
    """The first elements of an emote: Balu without what is around him. Absolute coordinates only (M L C Q Z)."""
    found = re.findall(r"<(path|ellipse)\b([^>]*)>", (root / f"emotes/belu-{name}.svg").read_text())
    out = []
    for i in keep:
        kind, text = found[i]
        a = dict(re.findall(r'([\w-]+)="([^"]*)"', text))
        if kind == "ellipse":
            turn = re.match(r"rotate\((\S+)", a.pop("transform", ""))
            a["d"] = ellipse(*(float(a.pop(k)) for k in ("cx", "cy", "rx", "ry")), float(turn[1]) if turn else 0)
        assert set(re.findall(r"[A-Za-z]", a["d"])) <= set("MLCQZ"), name
        out.append({k: a[k] for k in ("d", "fill", "fill-rule", "stroke", "stroke-width") if k in a})
    return out


def crop(shapes: list[Shape], x: float, y: float, size: float, flip: bool = False) -> list[Shape]:
    """The square at x, y on a 100 by 100 picture, mirrored if wanted."""
    z = 100 / size

    def move(d: str) -> str:
        at = iter(range(10**6))

        def num(m: re.Match[str]) -> str:
            v = float(m[0])
            if next(at) % 2:
                return n((v - y) * z)
            v = (v - x) * z
            return n(100 - v if flip else v)

        return re.sub(r"-?\d+(?:\.\d+)?", num, d)

    out = []
    for s in shapes:
        s = s | {"d": move(s["d"])}
        if "stroke" in s:
            s["stroke-width"] = n(float(s["stroke-width"]) * z + BOLD)
        elif s["fill"] == INK:
            s |= {"stroke": INK, "stroke-width": n(BOLD)}
        out.append(s)
    return out


def star(cx: float, cy: float, r: float, turn: float) -> str:
    """A soft starfish."""
    pts = []
    for i in range(10):
        a = math.radians(turn) + math.tau * i / 10
        q = r if i % 2 == 0 else r * 0.5
        pts.append((cx + q * math.cos(a), cy + q * math.sin(a)))
    mid = lambda p, q: ((p[0] + q[0]) / 2, (p[1] + q[1]) / 2)
    start = mid(pts[-1], pts[0])
    d = f"M {start[0]:.2f} {start[1]:.2f}"
    for i, p in enumerate(pts):
        e = mid(p, pts[(i + 1) % 10])
        d += f" Q {p[0]:.2f} {p[1]:.2f} {e[0]:.2f} {e[1]:.2f}"
    return d + " Z"


def water(y: float) -> list[Shape]:
    return [shape(f"M -6 {y} C 6 {y - 6} 14 {y + 5} 27 {y} C 40 {y - 5} 50 {y + 5} 62 {y} C 74 {y - 5} 84 {y + 5} 106 {y - 1} L 106 106 L -6 106 Z", WATER, INK)]


def portraits(root: Path) -> dict[str, list[Shape]]:
    hello, splash, lean = emote(root, "hello", range(4)), emote(root, "splash", range(3)), emote(root, "party", range(3))
    # His eye there is a puzzled one: the smiling one of the others instead.
    swim = emote(root, "confused", range(2)) + [shape("M 266 251 C 269 241 282 241 286 250", "none", INK, 5)]
    peek = crop(splash, 92, 52, 196)
    return {
        "wave": crop(hello, 50, 48, 212),
        "peek": peek + water(82),
        "music": crop(emote(root, "dev", range(6)), 92, 132, 186),
        "swim": crop(swim, -8, -8, 372),
        "captain": crop(lean, 46, 138, 190) + [
            shape("M 17 33 C 20 24 46 18 59 24 L 57 33 C 46 29 29 31 19 38 Z", BLUE, INK),
            shape("M 16 28 C 8 17 24 9 37 11 C 52 7 66 13 60 25 C 46 19 29 21 16 28 Z", WHITE, INK),
            shape("M 14 37 C 8 38 5 41 6 45 C 11 43 17 41 22 37", BLUE, INK),
            shape(ellipse(37.5, 25.5, 3, 3), GOLD, INK, 1.6),
        ],
        "starfish": crop(swim, 184, 130, 184) + [
            shape(star(60, 21, 17, -100), GOLD, INK),
            shape(ellipse(57.5, 19.5, 1.1, 1.1), INK), shape(ellipse(62.5, 19, 1.1, 1.1), INK),
        ],
        # A paper hat: the cone, two bands, the cone's edge over their ends, the rim, a pompom.
        "party": crop(emote(root, "dev", range(3)), 92, 127, 186, flip=True) + [
            shape("M 44 36 L 66 9 C 73 17 79 26 83 37 C 70 30 56 30 44 36 Z", BLUE),
            shape("M 53 26 C 60 22 68 22 76 25", "none", GOLD, 4),
            shape("M 60 17.5 C 63 15.5 66 15.5 70 16", "none", GOLD, 3.4),
            shape("M 44 36 L 66 9 C 73 17 79 26 83 37", "none", INK),
            shape("M 43 37 C 56 30 70 30 84 38", "none", INK, 7.4),
            shape("M 43 37 C 56 30 70 30 84 38", "none", WHITE, 3.4),
            shape(ellipse(66, 10, 4.4, 4.4), GOLD, INK, 2),
        ],
        "tail": crop(lean, 196, -22, 148) + water(76),
    }


def app_icon(root: Path) -> list[Shape]:
    """Balu looking out of the sky, with the signal of the wordmark: full size, so each system rounds it itself."""
    arcs = [shape(d, "none", BLUE, 5) for d in ("M 21.5 37 C 16.5 45 17 55 22.5 62", "M 11.5 30 C 4.5 43 5 58 12.5 69")]
    return [shape("M 0 0 L 100 0 L 100 100 L 0 100 Z", "#7ed3fc")] + crop(emote(root, "dev", range(3)), 60, 137, 182) + arcs


def vector_drawable(shapes: list[Shape]) -> str:
    """The same for Android's adaptive icon, whose outer sixth is for the system's own shape and motion."""
    out = []
    for s in shapes:
        a = [f'android:pathData="{s["d"]}"']
        if s["fill"] != "none":
            a.append(f'android:fillColor="{s["fill"]}"')
        if s.get("fill-rule") == "evenodd":
            a.append('android:fillType="evenOdd"')
        if "stroke" in s:
            a.append(f'android:strokeColor="{s["stroke"]}" android:strokeWidth="{s["stroke-width"]}" android:strokeLineCap="round" android:strokeLineJoin="round"')
        out.append(f"        <path {' '.join(a)}/>")
    return (
        "<!-- Drawn by assets/tools/draw_portraits.py; edit that, not this. -->\n"
        '<vector xmlns:android="http://schemas.android.com/apk/res/android" android:width="108dp" android:height="108dp" android:viewportWidth="108" android:viewportHeight="108">\n'
        '    <group android:translateX="15" android:translateY="15" android:scaleX="0.78" android:scaleY="0.78">\n' + "\n".join(out) + "\n    </group>\n</vector>\n"
    )


def main() -> None:
    root = Path(sys.argv[1] if len(sys.argv) > 1 else "assets")
    pictures = {f"portraits/{name}": shapes for name, shapes in portraits(root).items()} | {"app-icon": app_icon(root)}
    for name, shapes in pictures.items():
        body = "\n".join("<path " + " ".join(f'{k}="{v}"' for k, v in s.items()) + "/>" for s in shapes)
        head = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100" width="100" height="100" stroke-linecap="round" stroke-linejoin="round">'
        (root / f"brand/{name}.svg").write_text(f"{head}\n{body}\n</svg>\n")
    android = root.parent / "beluga-android/app/src/main/res/drawable/ic_launcher_foreground.xml"
    # Balu runs out of the picture on the right: in an adaptive icon he needs the rest of him.
    body = crop(emote(root, "dev", range(3)), 60, 137, 182)
    android.write_text(vector_drawable(body + app_icon(root)[-2:]))


if __name__ == "__main__":
    main()
