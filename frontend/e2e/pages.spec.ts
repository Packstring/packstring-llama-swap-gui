import { expect, openDemo, test } from './fixtures';

test('GPU lanes renders its main content', async ({ page }) => {
  await openDemo(page, 'lanes');
  await expect(page.getByRole('heading', { name: 'GPU lanes', level: 1 })).toBeVisible();
  await expect(page.getByText('AMD Radeon RX 7900 XTX', { exact: true }).first()).toBeVisible();
});

test('llama-swap renders its main content', async ({ page }) => {
  await openDemo(page, 'overview');
  await expect(page.getByRole('heading', { name: /^llama-swap/, level: 1 })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Status details', level: 2 })).toBeVisible();
});

test('Library renders its main content', async ({ page }) => {
  await openDemo(page, 'models');
  await expect(page.getByRole('heading', { name: 'Library', level: 1 })).toBeVisible();
  await expect(page.getByText('Qwen3 30B A3B', { exact: true }).first()).toBeVisible();
});

test('Explore renders its main content', async ({ page }) => {
  await openDemo(page, 'explore');
  await expect(page.getByRole('heading', { name: 'Explore', level: 1 })).toBeVisible();
  await expect(page.getByPlaceholder('Search Hugging Face for GGUF models')).toBeVisible();
});

test('Catalog renders its main content', async ({ page }) => {
  await openDemo(page, 'catalog');
  await expect(page.getByRole('heading', { name: 'Catalog', level: 1 })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Hosts', level: 2 })).toBeVisible();
});

test('Performance renders its main content', async ({ page }) => {
  await openDemo(page, 'performance');
  await expect(page.getByRole('heading', { name: 'Performance', level: 1 })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'GPU energy', level: 2 })).toBeVisible();
});

test('History renders its main content', async ({ page }) => {
  await openDemo(page, 'history');
  await expect(page.getByRole('heading', { name: 'History', level: 1 })).toBeVisible();
  await expect(page.getByText('Completed requests kept by Packstring')).toBeVisible();
});

test('Logs renders its main content', async ({ page }) => {
  await openDemo(page, 'logs');
  await expect(page.getByRole('heading', { name: 'Logs', level: 1 })).toBeVisible();
  await expect(page.getByText('Started llama-swap v171')).toBeVisible();
});

test('Config renders its main content', async ({ page }) => {
  await openDemo(page, 'config');
  await expect(page.getByRole('heading', { name: /^Config/, level: 1 })).toBeVisible();
  await expect(page.getByRole('heading', { name: /^Problems/, level: 3 })).toBeVisible();
});

test('Settings renders its main content', async ({ page }) => {
  await openDemo(page, 'settings');
  await expect(page.getByRole('heading', { name: 'Settings', level: 1 })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Share on my network', level: 2 })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Install and update llama-swap', level: 2 })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Packstring updates', level: 2 })).toBeVisible();
});
