# Themes

Each `*.json` file here is one built-in colour theme, hand-written data (not generated). The terminal app, the
desktop app and the Android app all read these same files:

| App | How it gets them |
|-----|------------------|
| TUI, desktop settings (Go) | `beluga-go/internal/theme/builtin/` holds a copy, embedded with `//go:embed`; `go generate ./internal/theme` refreshes it and `TestBuiltinCopyMatchesBrand` fails when the two differ |
| Desktop page | `import.meta.glob` in `desktop/frontend/src/lib/themes.ts` (bundled by Vite) |
| Android | the `brandAssets` Gradle task copies them into the APK's `assets/themes/` |

## Format (version 1)

```json
{
  "format": "beluga-theme",
  "version": 1,
  "id": "catppuccin-mocha",
  "name": "Catppuccin Mocha",
  "group": "community",
  "dark": true,
  "pair": "catppuccin-latte",
  "roles": { "bg": "#1e1e2e", "…": "…" }
}
```

- A theme is data, never code. Unknown keys are refused. Colours are `#rrggbb` only.
- `id`: lower-case letters, digits and `-`, at most 40 characters. `group`: `beluga`, `community` or `mine`.
- A custom or imported theme is always in the `mine` group, whatever it says, and can't use a built-in's `id` or `name`,
  nor a name that only differs in case, spaces, accents, variation selectors or letter width.
- `name`: 1 to 40 characters, no control, formatting, line-separator or invisible ones. Windows device names (`con`, …)
  are not IDs.
- Keys are exact: another spelling, or a key that comes twice, is refused.
- The desktop keeps custom themes as `themes/<id>.json` next to `desktop.toml` (at most 50, 16 KiB each), one theme per
  file. A file that fails any check is skipped, never deleted; only
  saving or deleting that theme touches its file.
- `pair` (optional): the theme of the other brightness that goes with this one when the app follows the system.
- `inherit` (custom themes only): a built-in id. The custom theme starts from it and sets only the roles it changes.
  Built-ins set every role.

## Roles

| Role | Used for | TUI field | Android `Roles` |
|------|----------|-----------|-----------------|
| `bg` | window background | `base` | `bg` |
| `panel` | sidebar, headers, dialogs, composer | | `panel` |
| `line` | borders, dividers | `border` | `line` |
| `text` | body text | `text` | `text` |
| `muted` | timestamps, hints | `muted` | `muted` |
| `accent` | links, the app name, focus fill | `accent` | `accent` |
| `onAccent` | text on a filled `accent` button | | `onAccent` |
| `inBubble` | incoming message bubble, selected row | `surface` | `inBubble` |
| `outBubble` | outgoing message bubble | | `outBubble` |
| `onOutBubble` | text in an outgoing bubble | | `onOutBubble` |
| `me` | your own name (TUI) | `me` | |
| `ok` | "Verified" | `good` | `ok` |
| `warn` | warnings, banners | `warn` | `warn` |
| `warnBg` | banner background | | `warnBg` |
| `danger` | destructive buttons (their label is `bg`) | `bad` | `danger` |
| `focus` | keyboard focus ring | `focus` | `focus` |
| `hover` | row under the pointer | | `hover` |

The desktop page sets each role as a CSS variable: `--bg`, `--panel`, `--line`, `--text`, `--muted`, `--accent`,
`--on-accent`, `--in-bubble`, `--out-bubble`, `--on-out-bubble`, `--me`, `--ok`, `--warn`, `--warn-bg`, `--danger`,
`--focus`, `--hover`.

## Contrast gate

Every theme, built-in or custom, must pass these pairs (WCAG 2 contrast ratio). A theme that fails is refused, with
the failing pair as the reason.

| Minimum | Pairs (foreground / background) |
|---------|----------------------------------|
| 4.5:1 | text/bg, text/panel, text/inBubble, text/hover, text/warnBg, muted/bg, muted/panel, muted/inBubble, muted/hover, accent/bg, accent/panel, accent/inBubble, onAccent/accent, onOutBubble/outBubble, ok/bg, ok/panel, ok/inBubble, ok/hover, danger/hover, danger/bg, danger/panel, warn/bg, warn/panel, warn/warnBg |
| 3:1 | me/bg, focus/bg, focus/panel |
| 1.15:1 | inBubble/bg, inBubble/panel, outBubble/bg, line/bg (edges that must show: bubbles, the selected row, lines) |

These are the pairs the apps draw. Text on a `danger` button is `bg`. A new pair in an app joins this table and all
three implementations. A focus ring always keeps a 2 px gap from what it surrounds, so it shows against `bg` or `panel`
and never against a bubble.

Go (`internal/theme`), TypeScript (`lib/themes.ts`) and Kotlin (`ui/Themes.kt`) implement the same rule.
`../theme-vectors.json` holds custom themes the Go and TypeScript readers must accept or refuse alike.
`../contrast-vectors.json` holds shared test values for the ratio.

On some palettes a role fell short of the gate in its published shade (mostly yellows, greens and greys on the light
themes). Those roles use a darker (light themes) or lighter (dark themes) shade of the same hue, the smallest step
that passes.

## Credits

The palettes are the work of their authors, used under their licences. Colour values are adapted as described above.

| Theme | Source | Licence |
|-------|--------|---------|
| Beluga light, Beluga dark, High contrast, Blueprint, Blueprint paper, Dawn, Dusk, Ink, Ink wash, Lagoon, Lagoon night, Linocut, Watercolour, Woodcut, Woodcut paper | this project | project licence |
| Catppuccin Latte, Frappé, Macchiato, Mocha | [catppuccin/palette](https://github.com/catppuccin/palette) | MIT |
| Nord | [nordtheme/nord](https://github.com/nordtheme/nord) | MIT |
| Gruvbox light, dark | [morhetz/gruvbox](https://github.com/morhetz/gruvbox) | MIT |
| Dracula | [dracula/dracula-theme](https://github.com/dracula/dracula-theme) | MIT |
| Tokyo Night | [enkia/tokyo-night-vscode-theme](https://github.com/enkia/tokyo-night-vscode-theme) | MIT |
| Rosé Pine, Rosé Pine Dawn | [rose-pine/rose-pine-theme](https://github.com/rose-pine/rose-pine-theme) | MIT |
| Solarized light, dark | [altercation/solarized](https://github.com/altercation/solarized) | MIT |
| Everforest | [sainnhe/everforest](https://github.com/sainnhe/everforest) | MIT |
| Kanagawa | [rebelot/kanagawa.nvim](https://github.com/rebelot/kanagawa.nvim) | MIT |
| One Dark | [atom/atom](https://github.com/atom/atom) (one-dark-syntax) | MIT |
