# Chat wallpapers

Small seamless tiles behind the conversation: `bubbles` until another one, or none, is chosen. Drawn for Beluga by `assets/tools/draw_wallpapers.py`
(fixed seed; edit the script and run it again, don't edit the SVGs), as round-capped marker lines like Balu's brand sheet.

| Tile | Drawing |
|------|---------|
| `signals` | the signal arcs of Balu and the wordmark |
| `bubbles` | air rising |
| `waves` | small swells, like the `~` of Belu Hand |
| `depths` | depth contours of a sea chart |
| `chart` | drafting paper with register crosses |
| `carved` | gouge marks of a block print, following a swirl |

Rules:

- Only `<path d="…"/>` elements in `currentColor`. The desktop turns a tile into a background image, Android draws the
  same paths once into a bitmap and repeats it. Static: nothing moves or is redrawn while scrolling.
- The tint is the theme's `accent` mixed into `bg` until it has a contrast of 1.16:1 (light) or 1.22:1 (dark), so a
  wallpaper is about as faint on every theme.
- No text sits on the pattern: bubbles and day chips are opaque, and the time line gets a `bg` plate.
