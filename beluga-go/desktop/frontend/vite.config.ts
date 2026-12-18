import { defineConfig } from "vite";
import { svelte } from "@sveltejs/vite-plugin-svelte";
import wails from "@wailsio/runtime/plugins/vite";
import { fileURLToPath } from "node:url";

// Only the tests read them: the contrast gate must be the same in Go, in Kotlin and here.
const gates = ["../../internal/theme", "../../../beluga-android/app/src/main/java/io/github/marinohq/beluga/ui"].map((p) => fileURLToPath(new URL(p, import.meta.url)));
// Brand tokens, emotes and the Belu Hand font come from the repo's assets/ (generated, never copied here).
const assets = fileURLToPath(new URL("../../../assets", import.meta.url));

export default defineConfig({
  server: {
    host: "127.0.0.1",
    port: Number(process.env.WAILS_VITE_PORT) || 9245,
    strictPort: true,
    fs: { allow: [".", assets, ...gates] },
  },
  build: { assetsInlineLimit: 0 }, // emotes as files: the CSP allows 'self' images
  plugins: [svelte(), wails("./bindings")],
  resolve: process.env.VITEST ? { conditions: ["browser"] } : undefined,
  test: {
    include: ["src/**/*.test.ts"],
    css: true, // app.css is checked against the themes
    environment: "jsdom",
    // A ceiling for a stuck test, not a speed check: the slowest test takes about 0.5 s here, but a busy CI runner ran
    // one 50 times slower than that and vitest's default 5 s failed it (docs/development.md: no flaky tests).
    testTimeout: 60_000,
    hookTimeout: 60_000,
  },
});
