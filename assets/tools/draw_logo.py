# /// script
# requires-python = ">=3.11"
# dependencies = []
# ///
"""Puts Balu beside the wordmark (assets/brand/logo.svg and logo-dark.svg, for light and dark pages). Both drawings are
our own and stay as they are (assets/emotes, assets/brand/wordmark.svg); only their places and the letters' colour change.

    uv run --script assets/tools/draw_logo.py [assets]
"""

import re
import sys
from pathlib import Path

INK, WHITE = "#1f2a3c", "#efffff"
W, H = 1010, 330


def inner(svg: str) -> str:
    return re.sub(r"<title>.*?</title>", "", re.search(r"<svg[^>]*>(.*)</svg>", svg, re.S)[1], flags=re.S).strip()


def logo(root: Path, dark: bool) -> str:
    # Without the bubbles: they are the colour of the sky, and here is none.
    balu = re.sub(r"<circle[^>]*/>", "", inner((root / "emotes/belu-hello.svg").read_text()))
    # A bolder outline, as in the portraits, so he still reads in a page's header.
    balu = balu.replace(f'fill="{INK}"', f'fill="{INK}" stroke="{INK}" stroke-width="2.6" stroke-linejoin="round"')
    balu = re.sub(r'stroke-width="2\.[68]"(?=[^>]*stroke-linecap)', 'stroke-width="4.4"', balu)
    word = inner((root / "brand/wordmark.svg").read_text())
    if dark:  # his outline shows on white only; the lines beside his fin would be lost
        word = word.replace(f'fill="{INK}"', f'fill="{WHITE}"')
        balu = re.sub(rf'(fill="none" stroke=)"{INK}"', rf'\1"{WHITE}"', balu)
    return (
        f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {W} {H}" width="{W}" height="{H}" role="img" aria-label="Beluga">\n'
        f'<g transform="translate(-60 -28) scale(1.04)">\n{balu}\n</g>\n'
        f'<g transform="translate(352 18) scale(0.97)">\n{word}\n</g>\n</svg>\n'
    )


def main() -> None:
    root = Path(sys.argv[1] if len(sys.argv) > 1 else "assets")
    (root / "brand/logo.svg").write_text(logo(root, dark=False))
    (root / "brand/logo-dark.svg").write_text(logo(root, dark=True))


if __name__ == "__main__":
    main()
