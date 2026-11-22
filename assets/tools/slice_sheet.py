# /// script
# requires-python = ">=3.12"
# dependencies = ["pillow", "numpy", "fonttools"]
# ///
"""Slice the Beluga brand sheet into emotes, icons, wordmark and glyphs.

Usage (from beluga/):
    uv run --script assets/tools/slice_sheet.py localspace/brand-source/beluga-emotes-sheet.jpg assets

Outputs (under <out>/):
    emotes/belu-*.png          transparent PNGs (color, de-fringed)
    emotes/belu-*.svg          layered vector traces (body, light blue, blue, ink), crisp at any size
    icons/*.png, icons/*.svg   transparent PNGs + potrace vectors (belu-signal blue)
    brand/wordmark.{png,svg}
    glyphs/png/*.png, glyphs/svg/*.svg   one file per character
    fonts/BeluHand-Regular.{otf,woff}    font built from the glyph vectors
    tools/_contact.png         contact sheet to eyeball the segmentation (debug)

Coordinates below are for the 2048x2048 source raster.
"""

from __future__ import annotations

import re
import shutil
import subprocess
import sys
import tempfile
from collections import deque
from dataclasses import dataclass, field
from pathlib import Path

import numpy as np
from PIL import Image, ImageDraw

BG = np.array([0x7E, 0xD3, 0xFC], dtype=float)  # belu-sky
INK = "#1F2A3C"  # belu-abyss
SIGNAL = "#3982F5"  # belu-signal
SKY = "#7ED3FC"  # belu-sky
WHITE = "#EFFFFF"  # belu-white

# --------------------------------------------------------------------------- regions
# (name, x0, y0, x1, y1): every connected component whose centroid falls inside
# a box is merged into that item.
EMOTES = [
    ("belu-signal", 100, 330, 480, 740),  # waves: connecting / online
    ("belu-singing", 480, 330, 860, 740),  # notes: new message
    ("belu-sleeping", 880, 330, 1130, 760),  # nightcap: offline / idle
    ("belu-sad", 1220, 330, 1500, 740),  # diving down with a tear: failed / unreachable
    ("belu-thinking", 1500, 330, 1950, 740),  # monocle + bubble: typing
    ("belu-searching", 100, 740, 480, 1010),  # magnifier: discovering peers
]
ICONS = [
    ("mic", 560, 760, 700, 1000),
    ("camera", 730, 820, 890, 960),
    ("more", 935, 820, 990, 980),
    ("sticker", 1010, 820, 1150, 980),
    ("video", 1190, 820, 1380, 980),
    ("phone", 1420, 800, 1540, 990),
    ("add", 1570, 820, 1720, 970),
    ("pin", 1740, 740, 1930, 1000),
]
WORDMARK = (600, 20, 1450, 320)

GLYPH_ROWS = [
    # (y0, y1, characters in reading order)
    (1080, 1250, "0123456789"),
    (1270, 1470, "AaBbCcDdEeFfGgHh"),
    (1470, 1680, "IiJjKkLlMmNnOoPpQq"),
    (1680, 1880, "RrSsTtUuVvWwXxYyZz"),
    (1880, 2048, ";:?!@#~´$%/\\-_`\"*+"),
]


# --------------------------------------------------------------------------- helpers
@dataclass
class Comp:
    ys: np.ndarray
    xs: np.ndarray
    box: tuple[int, int, int, int] = field(init=False)  # x0, y0, x1, y1 (exclusive)

    def __post_init__(self) -> None:
        self.box = (int(self.xs.min()), int(self.ys.min()), int(self.xs.max()) + 1, int(self.ys.max()) + 1)

    @property
    def cx(self) -> float:
        return float(self.xs.mean())

    @property
    def cy(self) -> float:
        return float(self.ys.mean())


def alpha_from(img: np.ndarray) -> np.ndarray:
    dist = np.sqrt(((img - BG) ** 2).sum(-1))
    return np.clip((dist - 28.0) / 52.0, 0.0, 1.0)


def components(mask: np.ndarray, min_px: int = 25) -> list[Comp]:
    h, w = mask.shape
    seen = np.zeros_like(mask, dtype=bool)
    out: list[Comp] = []
    fy, fx = np.nonzero(mask)
    for sy, sx in zip(fy.tolist(), fx.tolist(), strict=True):
        if seen[sy, sx]:
            continue
        q = deque([(sy, sx)])
        seen[sy, sx] = True
        ys: list[int] = []
        xs: list[int] = []
        while q:
            y, x = q.popleft()
            ys.append(y)
            xs.append(x)
            for ny in (y - 1, y, y + 1):
                for nx in (x - 1, x, x + 1):
                    if 0 <= ny < h and 0 <= nx < w and mask[ny, nx] and not seen[ny, nx]:
                        seen[ny, nx] = True
                        q.append((ny, nx))
        if len(ys) >= min_px:
            out.append(Comp(np.array(ys), np.array(xs)))
    return out


def union_box(cs: list[Comp]) -> tuple[int, int, int, int]:
    return (
        min(c.box[0] for c in cs),
        min(c.box[1] for c in cs),
        max(c.box[2] for c in cs),
        max(c.box[3] for c in cs),
    )


def _shift(a: np.ndarray, dy: int, dx: int) -> np.ndarray:
    """Shift without wrap-around (vacated cells are zero/False)."""
    out = np.zeros_like(a)
    h, w = a.shape[:2]
    out[max(dy, 0) : h + min(dy, 0), max(dx, 0) : w + min(dx, 0)] = a[
        max(-dy, 0) : h + min(-dy, 0), max(-dx, 0) : w + min(-dx, 0)
    ]
    return out


def _dilate(m: np.ndarray, r: int = 1) -> np.ndarray:
    out = m.copy()
    for _ in range(r):
        acc = out.copy()
        for dy in (-1, 0, 1):
            for dx in (-1, 0, 1):
                acc |= _shift(out, dy, dx)
        out = acc
    return out


HOLE_MIN_PX = 12  # enclosed pure-sky pockets at least this big are background (gaps, lens, inside of "0")


def cut_rgba(img: np.ndarray, alpha: np.ndarray, cs: list[Comp], pad: int = 8) -> Image.Image:
    """Crop the union of components with a clean alpha matte.

    - Background = sky pixels reachable from the crop border, plus large enclosed pure-sky holes.
      Everything else (the body, light-blue strokes inside the outline) stays fully opaque.
    - Edge pixels get alpha by projecting onto (nearest solid color - sky) and take that solid
      color, so no sky tint survives on dark backgrounds.
    """
    h, w = alpha.shape
    x0, y0, x1, y1 = union_box(cs)
    x0, y0, x1, y1 = max(0, x0 - pad), max(0, y0 - pad), min(w, x1 + pad), min(h, y1 + pad)
    rgb = img[y0:y1, x0:x1]
    item = np.zeros((y1 - y0, x1 - x0), dtype=bool)
    for c in cs:
        item[c.ys - y0, c.xs - x0] = True
    item = _dilate(item, 2)  # this item's pixels plus a little antialiasing margin
    dist = np.sqrt(((rgb - BG) ** 2).sum(-1))

    # 1. background reachable from outside (anything not belonging to this item counts as open)
    open_ = (dist <= 54) | ~item
    border = np.zeros_like(open_)
    border[0, :] = border[-1, :] = border[:, 0] = border[:, -1] = True
    bgm = np.zeros_like(open_)
    for comp in components(open_, min_px=1):
        if border[comp.ys, comp.xs].any():
            bgm[comp.ys, comp.xs] = True
    # 2. enclosed pure-sky pockets are background (gaps, lens glass, inside of "0") unless they are
    #    thin strokes drawn in a sky-like blue (e.g. a tear): a pocket must survive a 2px erosion
    pockets = (dist <= 30) & ~bgm
    thick = ~_dilate(~pockets, 2)
    for comp in components(pockets, min_px=HOLE_MIN_PX):
        if thick[comp.ys, comp.xs].any():
            bgm[comp.ys, comp.xs] = True

    # 3. matte: solid core = not background and at least 2px away from it
    near_bg = _dilate(bgm, 1)
    solid = ~near_bg
    color = np.where(solid[..., None], rgb, 0.0)
    have = solid.copy()
    for _ in range(6):  # propagate the nearest solid color outward into the edge band
        acc = np.zeros_like(color)
        cnt = np.zeros(have.shape)
        for dy in (-1, 0, 1):
            for dx in (-1, 0, 1):
                acc += _shift(color * have[..., None], dy, dx)
                cnt += _shift(have.astype(float), dy, dx)
        fill = ~have & (cnt > 0)
        color[fill] = acc[fill] / cnt[fill][:, None]
        have |= fill
    fg = np.where(have[..., None], color, rgb)
    v = fg - BG
    proj = ((rgb - BG) * v).sum(-1) / np.maximum((v * v).sum(-1), 1.0)
    a = np.where(solid, 1.0, np.clip(proj, 0.0, 1.0))
    a[bgm & ~_dilate(~bgm, 2)] = 0.0  # deep background
    a[~item & ~solid] = 0.0  # other items that leak into the crop
    out_rgb = np.where(solid[..., None], rgb, fg)
    out = np.dstack([np.clip(out_rgb, 0, 255), a * 255.0]).astype(np.uint8)
    return Image.fromarray(out, "RGBA")


def potrace_svg(bitmask: np.ndarray, color: str, tmp: Path, name: str, turd: int = 8) -> str:
    """Trace a boolean mask with potrace, return the inner <g> markup."""
    pbm = tmp / f"{name}.pbm"
    Image.fromarray(((~bitmask) * 255).astype(np.uint8)).convert("1").save(pbm)
    svg = tmp / f"{name}.svg"
    subprocess.run(
        ["potrace", "-s", "--flat", "-t", str(turd), "-a", "1.0", "-O", "0.4", "-C", color, "-o", str(svg), str(pbm)],
        check=True,
    )
    text = svg.read_text()
    m = re.search(r"(<g .*?</g>)", text, re.S)
    return m.group(1) if m else ""


def vector_emote(rgba: Image.Image, tmp: Path, name: str, k: int = 3) -> tuple[int, int, list[str]]:
    """Trace a color emote as stacked flat layers: body silhouette, light blue, blue, then ink on top.

    The drawings use a few flat colors, so each pixel is classed by luminance and blue shift
    (the blues are strongly blue-shifted, body and ink are near neutral). Works at k x the PNG size so
    potrace gets smoother edges. Returns (viewBox width, viewBox height, <g> layers).
    """
    w, h = rgba.size
    big = np.asarray(rgba.resize((w * k, h * k), Image.LANCZOS)).astype(float)
    rgb, a = big[..., :3], big[..., 3]
    sil = a > 128
    luma = 0.299 * rgb[..., 0] + 0.587 * rgb[..., 1] + 0.114 * rgb[..., 2]
    shift = rgb[..., 2] - rgb[..., 0]
    blue = (shift > 110) & (luma < 185)
    light = (shift > 70) & (luma >= 185) & (luma < 225)
    ink = ~blue & ~light & (luma < 178)
    # The silhouette is always outlined in ink on the sheet, but some stretches are drawn so lightly
    # that the threshold misses them: close those gaps with a thin rim (not around the blue pieces).
    ink |= sil & _dilate(~sil, 2 * k) & ~_dilate(blue | light, 2 * k)

    def keep_big(m: np.ndarray) -> np.ndarray:  # drop antialiasing specks between ink and body
        out = np.zeros_like(m)
        for c in components(m, min_px=40 * k * k):
            out[c.ys, c.xs] = True
        return out

    layers = [
        potrace_svg(sil, WHITE, tmp, f"{name}-body", turd=40),
        potrace_svg(keep_big(light & sil), SKY, tmp, f"{name}-light"),
        potrace_svg(keep_big(blue & sil), SIGNAL, tmp, f"{name}-blue"),
        potrace_svg(ink & sil, INK, tmp, f"{name}-ink", turd=6),
    ]
    return w * k, h * k, [g for g in layers if g]


def write_svg(path: Path, w: int, h: int, groups: list[str], size: tuple[int, int] | None = None) -> None:
    sw, sh = size or (w, h)  # display size, when the viewBox is a scaled trace
    path.write_text(
        f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {w} {h}" width="{sw}" height="{sh}">\n'
        + "\n".join(groups)
        + "\n</svg>\n"
    )


def assign(comps: list[Comp], boxes: list[tuple[str, int, int, int, int]]) -> dict[str, list[Comp]]:
    out: dict[str, list[Comp]] = {b[0]: [] for b in boxes}
    for c in comps:
        for name, x0, y0, x1, y1 in boxes:
            if x0 <= c.cx < x1 and y0 <= c.cy < y1:
                out[name].append(c)
                break
    return out


def group_row(comps: list[Comp], expected: int) -> list[list[Comp]]:
    """Merge components of one text row into glyphs (x-overlap, then tightest gaps)."""
    comps = sorted(comps, key=lambda c: c.box[0])
    groups: list[list[Comp]] = []
    for c in comps:
        if groups:
            gx0, _, gx1, _ = union_box(groups[-1])
            ov = min(gx1, c.box[2]) - max(gx0, c.box[0])
            if ov > 0.3 * min(gx1 - gx0, c.box[2] - c.box[0]):
                groups[-1].append(c)
                continue
        groups.append([c])
    while len(groups) > expected:  # merge the pair with the smallest gap (e.g. the two strokes of ")
        gaps = [union_box(groups[i + 1])[0] - union_box(groups[i])[2] for i in range(len(groups) - 1)]
        i = int(np.argmin(gaps))
        groups[i : i + 2] = [groups[i] + groups[i + 1]]
    return groups


GLYPH_NAMES = {
    ";": "semicolon", ":": "colon", "?": "question", "!": "exclam", "@": "at", "#": "numbersign",
    "~": "asciitilde", "´": "acute", "$": "dollar", "%": "percent", "/": "slash", "\\": "backslash",
    "-": "hyphen", "_": "underscore", "`": "grave", '"': "quotedbl", "*": "asterisk", "+": "plus",
    ".": "period", ",": "comma", " ": "space",
}


def glyph_name(ch: str) -> str:
    if ch.isdigit():
        return ["zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine"][int(ch)]
    return GLYPH_NAMES.get(ch, ch)


# --------------------------------------------------------------------------- font
def build_font(glyphs: dict[str, tuple[list[Comp], np.ndarray]], baselines: dict[str, int],
               cap_px: float, tmp: Path, out_dir: Path) -> None:
    from fontTools.fontBuilder import FontBuilder
    from fontTools.pens.t2CharStringPen import T2CharStringPen
    from fontTools.pens.transformPen import TransformPen
    from fontTools.svgLib.path import parse_path

    upm, cap = 1000, 700
    s = cap / cap_px
    side = 50
    order = [".notdef", "space"] + [glyph_name(c) for c in glyphs]
    cmap = {ord(" "): "space"} | {ord(c): glyph_name(c) for c in glyphs}
    charstrings, metrics = {}, {}

    nd = T2CharStringPen(500, None)
    for x0, y0, x1, y1 in ((50, 0, 450, 700),):
        nd.moveTo((x0, y0)); nd.lineTo((x1, y0)); nd.lineTo((x1, y1)); nd.lineTo((x0, y1)); nd.closePath()
    charstrings[".notdef"] = nd.getCharString(); metrics[".notdef"] = (500, 50)
    sp = T2CharStringPen(300, None); charstrings["space"] = sp.getCharString(); metrics["space"] = (300, 0)

    for ch, (cs, mask) in glyphs.items():
        gx0, _gy0, gx1, _gy1 = union_box(cs)
        name = glyph_name(ch)
        g = potrace_svg(mask, "#000000", tmp, f"font-{name}")
        width = round((gx1 - gx0) * s) + 2 * side
        pen = T2CharStringPen(width, None)
        base = baselines[ch]
        # potrace emits paths in a transform(0,H) scale(0.1,-0.1) group over the full mask
        H = mask.shape[0]
        tf = re.search(r'transform="translate\(([-\d.]+),([-\d.]+)\) scale\(([-\d.]+),([-\d.]+)\)"', g)
        tx, ty, sx, sy = (float(v) for v in tf.groups()) if tf else (0.0, float(H), 0.1, -0.1)
        # pixel (px,py) -> font units: x=(px-gx0)*s+side, y=(base-py)*s
        # potrace path coord (u,v): px = tx + sx*u, py = ty + sy*v
        a, d = s * sx, -s * sy
        e, f = (tx - gx0) * s + side, (base - ty) * s
        tpen = TransformPen(pen, (a, 0, 0, d, e, f))
        for dpath in re.findall(r' d="([^"]+)"', g):
            parse_path(dpath, tpen)
        charstrings[name] = pen.getCharString()
        metrics[name] = (width, side)

    fb = FontBuilder(upm, isTTF=False)
    fb.setupGlyphOrder(order)
    fb.setupCharacterMap(cmap)
    fb.setupCFF("BeluHand-Regular", {"FullName": "Belu Hand Regular"}, charstrings, {})
    fb.setupHorizontalMetrics(metrics)
    fb.setupHorizontalHeader(ascent=900, descent=-260)
    fb.setupNameTable({"familyName": "Belu Hand", "styleName": "Regular",
                       "version": "Version 0.1", "copyright": "Beluga brand lettering (custom)"})
    fb.setupOS2(sTypoAscender=900, sTypoDescender=-260, usWinAscent=950, usWinDescent=300,
                sxHeight=round(cap * 0.72), sCapHeight=cap)
    fb.setupPost()
    out_dir.mkdir(parents=True, exist_ok=True)
    fb.save(str(out_dir / "BeluHand-Regular.otf"))
    fb.font.flavor = "woff"
    fb.save(str(out_dir / "BeluHand-Regular.woff"))


# --------------------------------------------------------------------------- main
def main(src: str, out: str) -> int:
    if not shutil.which("potrace"):
        print("potrace not found (dnf install potrace)", file=sys.stderr)
        return 1
    img = np.asarray(Image.open(src).convert("RGB")).astype(float)
    alpha = alpha_from(img)
    mask = alpha > 0.5
    comps = components(mask)
    outp = Path(out)
    for sub in ("emotes", "icons", "brand", "glyphs/png", "glyphs/svg", "fonts", "tools"):
        (outp / sub).mkdir(parents=True, exist_ok=True)

    contact = Image.fromarray(img.astype(np.uint8)).convert("RGB")
    draw = ImageDraw.Draw(contact)

    with tempfile.TemporaryDirectory() as td:
        tmp = Path(td)
        ink_mask = np.sqrt(((img - np.array([0x1F, 0x2A, 0x3C])) ** 2).sum(-1)) < 110
        blue = np.array([0x39, 0x82, 0xF5])
        blue_mask = (np.sqrt(((img - blue) ** 2).sum(-1)) < 95) & ~ink_mask

        # emotes (color PNG + layered SVG)
        for name, cs in assign(comps, EMOTES).items():
            rgba = cut_rgba(img, alpha, cs)
            rgba.save(outp / "emotes" / f"{name}.png")
            vw, vh, layers = vector_emote(rgba, tmp, name)
            write_svg(outp / "emotes" / f"{name}.svg", vw, vh, layers, size=rgba.size)
            draw.rectangle(union_box(cs), outline="red", width=4)

        # icons (PNG + SVG in belu-signal)
        for name, cs in assign(comps, ICONS).items():
            cut_rgba(img, alpha, cs).save(outp / "icons" / f"{name}.png")
            x0, y0, x1, y1 = union_box(cs)
            x0, y0, x1, y1 = x0 - 6, y0 - 6, x1 + 6, y1 + 6
            sub = mask[y0:y1, x0:x1]
            write_svg(outp / "icons" / f"{name}.svg", x1 - x0, y1 - y0, [potrace_svg(sub, SIGNAL, tmp, name)])
            draw.rectangle((x0, y0, x1, y1), outline="orange", width=4)

        # wordmark (two-tone SVG + PNG)
        wx0, wy0, wx1, wy1 = WORDMARK
        wcs = [c for c in comps if wx0 <= c.cx < wx1 and wy0 <= c.cy < wy1]
        cut_rgba(img, alpha, wcs).save(outp / "brand" / "wordmark.png")
        x0, y0, x1, y1 = union_box(wcs)
        x0, y0, x1, y1 = x0 - 8, y0 - 8, x1 + 8, y1 + 8
        write_svg(outp / "brand" / "wordmark.svg", x1 - x0, y1 - y0, [
            potrace_svg(ink_mask[y0:y1, x0:x1], INK, tmp, "wm-ink"),
            potrace_svg(blue_mask[y0:y1, x0:x1], SIGNAL, tmp, "wm-arc"),
        ])
        draw.rectangle((x0, y0, x1, y1), outline="purple", width=4)

        # glyphs
        glyphs: dict[str, tuple[list[Comp], np.ndarray]] = {}
        baselines: dict[str, int] = {}
        caps: list[int] = []
        for ry0, ry1, chars in GLYPH_ROWS:
            row = [c for c in comps if ry0 <= c.cy < ry1 and c.box[3] - c.box[1] < 260]
            groups = group_row(row, len(chars))
            if len(groups) != len(chars):
                print(f"row {chars!r}: found {len(groups)} glyphs, expected {len(chars)}", file=sys.stderr)
            # baseline = median bottom of glyphs without descenders
            no_desc = [union_box(g)[3] for g, ch in zip(groups, chars, strict=False)
                       if ch not in "gjpqyQ;,_" and not ch.isspace()]
            base = int(np.median(no_desc))
            for g, ch in zip(groups, chars, strict=False):
                gx0, gy0, gx1, gy1 = union_box(g)
                if ch.isupper():
                    caps.append(base - gy0)
                m = np.zeros_like(mask)
                for c in g:
                    m[c.ys, c.xs] = True
                glyphs[ch] = (g, m)
                baselines[ch] = base
                draw.rectangle((gx0, gy0, gx1, gy1), outline="green", width=2)
                draw.text((gx0, gy1 + 2), ch, fill="black")

        # derive '.' from the dot of 'i' and ',' from the tail of ';'
        if "i" in glyphs:
            dot = min(glyphs["i"][0], key=lambda c: c.box[1])
            m = np.zeros_like(mask); m[dot.ys, dot.xs] = True
            glyphs["."] = ([dot], m); baselines["."] = dot.box[3]
        if ";" in glyphs:
            tail = max(glyphs[";"][0], key=lambda c: c.box[3])
            m = np.zeros_like(mask); m[tail.ys, tail.xs] = True
            glyphs[","] = ([tail], m); baselines[","] = baselines[";"]

        for ch, (g, m) in glyphs.items():
            name = glyph_name(ch)
            cut_rgba(img, alpha, g).save(outp / "glyphs" / "png" / f"{name}.png")
            x0, y0, x1, y1 = union_box(g)
            x0, y0, x1, y1 = x0 - 4, y0 - 4, x1 + 4, y1 + 4
            write_svg(outp / "glyphs" / "svg" / f"{name}.svg", x1 - x0, y1 - y0,
                      [potrace_svg(m[y0:y1, x0:x1], INK, tmp, f"g-{name}")])

        cap_px = float(np.median(caps)) if caps else 120.0
        build_font(glyphs, baselines, cap_px, tmp, outp / "fonts")

    contact.resize((1024, 1024)).save(outp / "tools" / "_contact.png")
    print(f"components={len(comps)} glyphs={len(glyphs)} cap_px={cap_px:.0f}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1], sys.argv[2]))
