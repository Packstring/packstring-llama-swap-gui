import { test as base, expect, type Page } from '@playwright/test';

export const test = base.extend({
  page: async ({ page }, use) => {
    const browserErrors: string[] = [];
    page.on('console', (message) => {
      if (message.type() === 'error') browserErrors.push(`console: ${message.text()}`);
    });
    page.on('pageerror', (error) => browserErrors.push(`page: ${error.message}`));

    await use(page);

    expect(browserErrors, browserErrors.join('\n')).toEqual([]);
  },
});

export { expect };

export async function openDemo(page: Page, hash = '') {
  await page.goto(`/${hash ? `#${hash}` : ''}`);
}
