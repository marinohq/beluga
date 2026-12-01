# Beluga Brand Kit

The source sheet isn't in the repository. Every asset below that the sheet holds is generated from it with
`uv run --script assets/tools/slice_sheet.py <sheet.jpg> assets`
(requires `potrace`). Preview: `brand/preview.png`. Segmentation check: `tools/_contact.png`.

Mascot: **Balu**.

## Palette (sampled from the sheet)
| Token | Hex | Use |
|-------|-----|-----|
| `belu-sky` | `#7ED3FC` | Primary background |
| `belu-foam` | `#A7E4FD` | Light surfaces, hover |
| `belu-tide` | `#70B4DD` | Borders, secondary |
| `belu-signal` | `#3982F5` | Icons, links, accent |
| `belu-deep` | `#3475D9` | Pressed/active (nightcap blue) |
| `belu-abyss` | `#1F2A3C` | Wordmark, body text, outlines |
| `belu-white` | `#EFFFFF` | Balu body, cards |

Machine-readable versions: `tokens.css`, `tokens.json`.

Type, spacing and shape are not in the sheet: they live in the hand-written `system.css` (mirrored in `system.json`),
with the roles in `design-system.md`. The slicer never writes those three files.

## Emotes → app states (`assets/emotes/*.{png,svg}`, transparent, de-fringed)
| File | Emote | Suggested state |
|------|-------|-----------------|
| `belu-signal.png` | signal waves | connecting / online |
| `belu-singing.png` | music notes | new message / happy |
| `belu-sleeping.png` | nightcap, "zzz" | offline / idle / do-not-disturb |
| `belu-sad.png` | diving down, blue tear | sad: transfer failed / peer unreachable |
| `belu-thinking.png` | monocle + thought bubble | typing / thinking |
| `belu-searching.png` | magnifier | discovering peers / search |

Each emote also comes as `belu-*.svg`: a layered trace (body, light blue, blue, ink stacked as flat potrace
layers, 7–23 KB). Use the SVG wherever Balu is shown larger than the PNG or on HiDPI screens. The PNG is the
reference when the trace loses a detail, such as faint strokes or the magnifier glint.

Ten more come as SVG only. They are not on the sheet, so the slicer does not make them and does not touch them:
`belu-confused` · `belu-dev` · `belu-hello` · `belu-key` · `belu-letter` · `belu-lock` · `belu-p2p` · `belu-party` ·
`belu-sonar` · `belu-splash`. The website uses them.

## Contact portraits (`assets/brand/portraits/`)
One Balu per contact, for a small circle: drawn from the emotes by `assets/tools/draw_portraits.py`, rules in
[`portraits/README.md`](portraits/README.md).

## App icon (`assets/brand/app-icon.svg`)
Drawn by `assets/tools/draw_portraits.py`, which also writes Android's adaptive foreground. `beluga-go/desktop/build/`
holds copies: `appicon.png` (1024 px) and `linux/icons/` (48 to 256 px, also in notifications), rendered with corners rounded by 22 %, and the SVG in
`appicon.icon/` for macOS.

## Icons (`assets/icons/<name>.{svg,png}`)
`mic` · `camera` · `more` · `sticker` · `video` · `phone` · `add` · `pin`. Rounded outline style; SVGs are traced in `belu-signal`.

## Wordmark
`assets/brand/wordmark.svg` (two-tone: `belu-abyss` text + `belu-signal` arc) and `wordmark.png`.

`assets/brand/logo.svg` and `logo-dark.svg` put Balu beside it, for light and dark pages (`assets/tools/draw_logo.py`).

## Typography: **Belu Hand** (custom lettering)
- `assets/fonts/BeluHand-Regular.{otf,woff}`: font built from the traced lettering (UPM 1000, cap height 700).
- Glyphs: `A–Z a–z 0–9 ; : ? ! @ # ~ ´ $ % / \ - _ ` " * +` and space. `.` is derived from the dot of `i`, `,` from the tail of `;`.
- **Missing** (not on the sheet): `' ( ) [ ] { } & = < > ^ | €` and accented letters. Use a fallback such as
  `font-family: "Belu Hand", "Nunito", system-ui, sans-serif;`. Draw more glyphs on a future sheet to fill the gaps.
- Per-glyph files: `assets/glyphs/{svg,png}/<glyphname>.*` (PostScript names, e.g. `a`, `A`, `zero`, `question`).
- No kerning yet, and spacing uses fixed 50-unit side bearings.

## TODO
- [ ] Higher-resolution originals (the sheet is a single 2048px JPEG, so traces inherit some JPEG wobble)
- [ ] Kerning pairs for Belu Hand; missing punctuation glyphs
