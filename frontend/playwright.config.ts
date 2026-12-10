import { defineConfig, devices } from '@playwright/test';

// Port 9247 keeps the suite clear of a demo you already have open on 9246.
export default defineConfig({
  testDir: './e2e',
  forbidOnly: !!process.env.CI,
  retries: process.env.CI ? 1 : 0,
  reporter: [['html', { outputFolder: 'playwright-report', open: 'never' }]],
  use: {
    baseURL: 'http://127.0.0.1:9247',
    screenshot: 'only-on-failure',
    trace: 'retain-on-failure',
  },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
  webServer: {
    command: 'npm run demo',
    env: { WAILS_VITE_PORT: '9247' },
    url: 'http://127.0.0.1:9247',
    reuseExistingServer: !process.env.CI,
    timeout: 120_000,
  },
});
