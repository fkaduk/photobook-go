const { defineConfig, devices } = require("@playwright/test");

module.exports = defineConfig({
  testDir: "./tests/e2e",
  fullyParallel: false,
  workers: 1,
  forbidOnly: Boolean(process.env.CI),
  retries: 0,
  timeout: 30_000,
  expect: {
    timeout: 5_000,
  },
  reporter: [
    ["list"],
    ["html", { outputFolder: "build/playwright-report", open: "never" }],
  ],
  outputDir: "build/test-results",
  use: {
    baseURL: "http://127.0.0.1:4173",
    trace: "retain-on-failure",
    screenshot: "only-on-failure",
  },
  projects: [
    {
      name: "setup-chromium",
      testMatch: "setup.spec.js",
      use: {
        ...devices["Desktop Chrome"],
        viewport: { width: 1440, height: 900 },
      },
    },
    {
      name: "import-chromium",
      testMatch: [
        "import.spec.js",
        "edit.spec.js",
        "assign.spec.js",
        "layout.spec.js",
        "cover.spec.js",
      ],
      use: {
        ...devices["Desktop Chrome"],
        baseURL: "http://127.0.0.1:4174",
        viewport: { width: 1440, height: 900 },
      },
    },
  ],
  webServer: [
    {
      command:
        "mkdir -p build/e2e-setup && ./build/photobook-go -addr 127.0.0.1:4173 -dsn build/e2e-setup/photobook.db",
      url: "http://127.0.0.1:4173/",
      reuseExistingServer: false,
      timeout: 30_000,
      stdout: "ignore",
      stderr: "pipe",
      gracefulShutdown: {
        signal: "SIGTERM",
        timeout: 1_000,
      },
    },
    {
      command:
        "mkdir -p build/e2e-import && ./build/photobook-go -addr 127.0.0.1:4174 -dsn build/e2e-import/photobook.db",
      url: "http://127.0.0.1:4174/",
      reuseExistingServer: false,
      timeout: 30_000,
      stdout: "ignore",
      stderr: "pipe",
      gracefulShutdown: { signal: "SIGTERM", timeout: 1_000 },
    },
  ],
});
