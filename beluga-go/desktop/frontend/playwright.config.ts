import { defineConfig } from "@playwright/test";

// Runs against the real app in Wails server mode with real nodes; e2e/run.sh sets everything up.
export default defineConfig({
  testDir: "e2e",
  testMatch: process.env.E2E_SPEC ?? "chat.spec.ts",
  timeout: 60_000,
  retries: 0,
  workers: 1,
  // e2e/run.sh names a JUnit file per run when CI asks for results (E2E_JUNIT_DIR).
  reporter: process.env.PLAYWRIGHT_JUNIT_OUTPUT_FILE ? [["list"], ["junit"]] : "list",
  use: { baseURL: process.env.APP_URL ?? "http://localhost:34115", headless: true },
});
