// Builds the real page with e2e/page/stub.ts in place of lib/node.ts, and serves it with the app's own CSP.
import { defineConfig } from "vite";
import { svelte } from "@sveltejs/vite-plugin-svelte";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

const at = (p: string) => fileURLToPath(new URL(p, import.meta.url));
const csp = [...readFileSync(at("../../../main.go"), "utf8").match(/const csp = ("[^\n]*\n[^\n]*")/)![1].matchAll(/"([^"]*)"/g)].map((m) => m[1]).join("");

export default defineConfig({
  root: at("../.."),
  build: { assetsInlineLimit: 0, outDir: at("../../node_modules/.cache/beluga-page"), emptyOutDir: true },
  preview: { host: "127.0.0.1", headers: { "Content-Security-Policy": csp } },
  plugins: [
    {
      name: "stub-node",
      enforce: "pre",
      resolveId: (id, from) => (/(^|\/)node$/.test(id) && from?.includes("/src/") ? at("./stub.ts") : null),
    },
    svelte(),
  ],
});
