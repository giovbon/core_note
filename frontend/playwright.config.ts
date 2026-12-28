import path from "node:path";
import { fileURLToPath } from "node:url";
import { defineConfig, devices } from "@playwright/test";

const root = path.resolve(fileURLToPath(new URL("..", import.meta.url)));
const port = Number(process.env.E2E_PORT ?? 18765);
const password = "e2e-password-1234";
const env = Object.fromEntries(
  Object.entries({
    ...process.env,
    E2E_PORT: String(port),
    E2E_ROOT: root,
    E2E_SERVER_BINARY: path.join(root, ".run", "e2e", "notes-core"),
    NOTES_AUTH_PASSWORD: password,
    NOTES_EMBEDDING_WORKER: "off",
  }).filter((entry): entry is [string, string] => entry[1] !== undefined),
);

export default defineConfig({
  testDir: "./e2e",
  timeout: 30_000,
  expect: {
    timeout: 10_000,
    toHaveScreenshot: {
      animations: "disabled",
      caret: "hide",
      maxDiffPixelRatio: 0.005,
    },
  },
  fullyParallel: false,
  workers: 1,
  reporter: "list",
  use: {
    baseURL: `http://127.0.0.1:${port}`,
    trace: "retain-on-failure",
    viewport: { width: 1280, height: 800 },
    timezoneId: "UTC",
  },
  webServer: {
    command: "bash ../scripts/e2e-server.sh",
    url: `http://127.0.0.1:${port}/api/health`,
    reuseExistingServer: false,
    timeout: 120_000,
    env,
  },
  projects: [
    {
      name: "chromium",
      use: {
        ...devices["Desktop Chrome"],
        viewport: { width: 1280, height: 800 },
      },
    },
  ],
});
