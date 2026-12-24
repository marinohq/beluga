// @ts-check
// Static site only: no analytics, no third-party fonts or CDNs.
// BELUGA_SITE / BELUGA_BASE / BELUGA_REPO_URL configure the deployment without hardcoded paths.
import { defineConfig } from "astro/config";
import starlight from "@astrojs/starlight";
import { copyFile, readFile, readdir, writeFile } from "node:fs/promises";
import { fileURLToPath } from "node:url";

/** Error pages (src/content/docs/<code>.md) also go out as flat dist/<code>.html, the name static hosts
 *  and `error_page`-style server configs expect. Astro already writes 404.html and 500.html itself. */
/** @type {import("astro").AstroIntegration} */
const flatErrorPages = {
  name: "beluga-flat-error-pages",
  hooks: {
    "astro:build:done": async ({ dir }) => {
      const out = fileURLToPath(dir);
      for (const entry of await readdir(out, { withFileTypes: true })) {
        if (entry.isDirectory() && /^[45]\d\d$/.test(entry.name)) {
          await copyFile(`${out}${entry.name}/index.html`, `${out}${entry.name}.html`);
        }
      }
    },
  },
};

/** Starlight adds its script to every page. The invite page allows only its own (src/pages/invite/index.astro), so the
 *  browser would block this one: take it out. */
/** @type {import("astro").AstroIntegration} */
const invitePageAlone = {
  name: "beluga-invite-page-alone",
  hooks: {
    "astro:build:done": async ({ dir }) => {
      const page = new URL("invite/index.html", dir);
      const html = await readFile(page, "utf8");
      await writeFile(page, html.replace(/<script type="module" src="[^"]*"><\/script>/g, ""));
    },
  },
};

const repoUrl = process.env.BELUGA_REPO_URL ?? "https://github.com/marinohq/beluga";

export default defineConfig({
  site: process.env.BELUGA_SITE,
  base: process.env.BELUGA_BASE ?? "/",
  integrations: [
    flatErrorPages,
    invitePageAlone,
    starlight({
      title: "Beluga",
      // src/content/docs/404.md is the site's own 404 page (with the other error pages); Starlight's built-in one
      // would conflict with it.
      disable404Route: true,
      description: "Private, server-less peer-to-peer chat and file exchange. A university research project.",
      logo: { src: "./src/assets/belu-signal.svg", alt: "Balu" },
      favicon: "/brand/emotes/belu-signal.svg",
      customCss: ["./src/styles/brand.css"],
      // Critical CSS before any stylesheet: the canvas is never white in dark mode, even for one frame.
      head: [
        { tag: "meta", attrs: { name: "color-scheme", content: "dark light" } },
        // Own light/dark themes: Dark Reader leaves the site alone instead of recoloring it.
        { tag: "meta", attrs: { name: "darkreader-lock" } },
        {
          tag: "style",
          content:
            "html{background:#121a26;color-scheme:dark}" + "html[data-theme=light]{background:#fff;color-scheme:light}",
        },
      ],
      // Code blocks: ec.config.mjs (brand syntax themes in src/code-themes/).
      components: {
        ThemeSelect: "./src/components/ThemeSelect.astro",
        SiteTitle: "./src/components/SiteTitle.astro",
        Hero: "./src/components/Hero.astro",
        Head: "./src/components/Head.astro",
      },
      social: [{ icon: "github", label: "Source", href: repoUrl }],
      editLink: { baseUrl: `${repoUrl}/edit/main/beluga-web/` },
      lastUpdated: false,
      sidebar: [
        { label: "Overview", link: "/docs/" },
        { label: "Start here", items: [{ autogenerate: { directory: "docs/start" } }] },
        { label: "Guides", items: [{ autogenerate: { directory: "docs/guides" } }] },
        { label: "Concepts", items: [{ autogenerate: { directory: "docs/concepts" } }] },
        { label: "Reference", items: [{ autogenerate: { directory: "docs/reference" } }] },
      ],
    }),
  ],
});
