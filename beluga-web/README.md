# beluga-web

Landing page and user documentation for Beluga, built with [Astro](https://astro.build) and
[Starlight](https://starlight.astro.build). Static output only: no analytics, no third-party fonts or CDNs, and local
search (Pagefind). Light and dark themes follow the system setting, with a switch in the header.

```sh
pnpm install
pnpm dev        # local dev server
pnpm build      # static site in dist/
```

Requires Node 22.22 or newer (Astro is pinned to 7.4.1, the newest release that supports Node 22.22).

## Single source

`scripts/sync-docs.mjs` runs before `dev` and `build`. It copies `PRIVACY.md`, `docs/threat-model.md` and the specs in
`spec/` into `src/content/docs/docs/reference/`, and the brand assets from `../assets/`. Those copies are git-ignored: edit
the originals in the repository, never the generated pages.

## Deployment settings

| Variable | Default | Use |
|----------|---------|-----|
| `BELUGA_SITE` | unset | Full site URL, for example a GitHub or Codeberg Pages URL |
| `BELUGA_BASE` | `/` | Sub-path when the site is not served from the domain root |
| `BELUGA_REPO_URL` | the GitHub repository | Target for "Edit page" links and links to repository files |

## Layout

- `/` is the landing page: `src/pages/index.astro` with `src/styles/landing.css`. Plain Astro and CSS with
  small scripts (`src/scripts/`): Balu's calf that swims after you, the menu, the copy button, the terminal. Unbuilt
  features carry a "Planned" chip. The "Who can see what" table follows `PRIVACY.md` and the status list follows
  `docs/architecture.md`, so update them together.
- `/docs/` is Starlight. Hand-written pages live in `src/content/docs/docs/` (`start/`, `guides/`, `concepts/`).
- Error pages sit at the root of `src/content/docs/`. Brand overrides are in
`src/styles/brand.css`; the palette itself comes from `assets/brand/tokens.css`.
Starlight component overrides live in `src/components/`: a branded theme toggle (`ThemeSelect`), the logo in the header
(`SiteTitle`, `Logo`) and a hero that never upscales Balu (`Hero`). All motion switches off under `prefers-reduced-motion`. The error pages are `src/content/docs/<code>.md`.

## Error pages

Each page has its own Balu emote and is built as a flat `dist/<code>.html`: 400, 403, 404, 410, 429, 500, 502, 503,
504. GitHub Pages and Codeberg Pages only use `404.html`. The others are there for hosts that let you map status codes
(nginx `error_page 503 /503.html;`, Caddy `handle_errors`, Apache `ErrorDocument`). To add one, copy an existing
page, change `errorCode`, the copy and the emote. Error pages are excluded from search and marked `noindex`.

## Download button

`src/lib/release.ts` reads the newest GitHub release while the site is built (`src/components/Download.astro` shows it), so a
visitor's browser asks nobody else. Without a release or a network the button offers the build from source. To try it
with made-up releases, point `BELUGA_RELEASES` at a JSON file shaped like GitHub's release list:
`BELUGA_RELEASES=releases.json pnpm build`. Publishing a release rebuilds the site (`.github/workflows/release.yml`).
