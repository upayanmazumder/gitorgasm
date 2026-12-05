import { defineConfig, devices } from '@playwright/test';

const web = 'http://127.0.0.1:3100';

export default defineConfig({
  testDir: './e2e',
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  retries: process.env.CI ? 1 : 0,
  reporter: process.env.CI ? [['github'], ['list']] : 'list',
  use: { baseURL: web, trace: 'retain-on-failure' },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
  webServer: [
    {
      command: 'node e2e/fixture-api.mjs',
      url: 'http://127.0.0.1:3199/v1/me',
      reuseExistingServer: !process.env.CI,
    },
    {
      command: 'pnpm build && pnpm start -p 3100',
      url: web,
      env: { API_ORIGIN: 'http://127.0.0.1:3199' },
      reuseExistingServer: !process.env.CI,
      timeout: 300_000,
    },
  ],
});
