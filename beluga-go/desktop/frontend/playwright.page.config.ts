import { defineConfig } from "@playwright/test";

// The page alone, on made-up data (e2e/page/stub.ts): what it looks like and where the keyboard goes. No node, no Go.
const port = Number(process.env.PAGE_PORT) || 34117;
const vite = "pnpm exec vite";
const config = "--config e2e/page/vite.config.ts";
export default defineConfig({
  testDir: "e2e/page",
  outputDir: "test-results/page",
  timeout: 300_000,
  retries: 0,
  workers: Number(process.env.PAGE_WORKERS) || undefined,
  fullyParallel: true,
  // e2e/run.sh names a JUnit file per run when CI asks for results (E2E_JUNIT_DIR).
  reporter: process.env.PLAYWRIGHT_JUNIT_OUTPUT_FILE ? [["list"], ["junit"]] : "list",
  webServer: {
    command: `${vite} build ${config} && ${vite} preview ${config} --port ${port} --strictPort`,
    url: `http://127.0.0.1:${port}/`,
    reuseExistingServer: false,
  },
  use: { baseURL: `http://127.0.0.1:${port}`, headless: true, trace: "retain-on-failure" },
});
