import { defineConfig, devices } from "@playwright/test";

const port = Number(process.env.E2E_PORT ?? 18765);
const password = "e2e-password-1234";
const env = Object.fromEntries(
  Object.entries({
    ...process.env,
    E2E_PORT: String(port),
    NOTES_AUTH_PASSWORD: password,
  }).filter((entry): entry is [string, string] => entry[1] !== undefined),
);

export default defineConfig({
  testDir: "./e2e",
  timeout: 30_000,
  expect: { timeout: 10_000 },
  fullyParallel: false,
  workers: 1,
  reporter: "list",
  use: {
    baseURL: `http://127.0.0.1:${port}`,
    trace: "retain-on-failure",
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
      use: { ...devices["Desktop Chrome"] },
    },
  ],
});
