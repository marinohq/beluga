// Expressive Code (docs code blocks). Starlight wants theme objects in this file, not in astro.config.mjs.
// Brand syntax themes: src/code-themes/ (sky keywords, kelp strings, treasure-gold numbers, coral types).
// After changing anything here, delete node_modules/.astro/data-store.json: Astro caches rendered Markdown, and
// stale pages keep linking the previous code-block stylesheet, which no longer exists (unstyled code blocks).
import { readFileSync } from "node:fs";
import { defineEcConfig } from "@astrojs/starlight/expressive-code";

const theme = (name) => JSON.parse(readFileSync(new URL(`./src/code-themes/${name}.json`, import.meta.url), "utf8"));

export default defineEcConfig({
  themes: [theme("beluga-dark"), theme("beluga-light")],
  styleOverrides: {
    borderRadius: "0.6rem",
    codeSelectionBackground: "rgb(57 130 245 / 0.35)",
    frames: {
      editorActiveTabIndicatorTopColor: "var(--sl-color-accent)",
      frameBoxShadowCssValue: "0 8px 24px -16px rgb(57 130 245 / 0.5)",
      terminalTitlebarDotsForeground: "var(--belu-tide)",
      // Title bars in the water colours instead of the stock grey.
      terminalTitlebarBackground: ({ theme }) => (theme.type === "dark" ? "#12233a" : "#dcf1fc"),
      terminalTitlebarBorderBottomColor: ({ theme }) => (theme.type === "dark" ? "#1c3550" : "#b9e2f7"),
      editorTabBarBackground: ({ theme }) => (theme.type === "dark" ? "#12233a" : "#dcf1fc"),
      editorActiveTabBackground: ({ theme }) => (theme.type === "dark" ? "#0b1626" : "#f3fbff"),
    },
  },
});
