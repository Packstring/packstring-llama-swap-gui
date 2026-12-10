import { expect, openDemo, test } from './fixtures';

const pages = [
  ['GPU lanes', 'GPU lanes'],
  ['llama-swap', /^llama-swap/],
  ['Library', 'Library'],
  ['Explore', 'Explore'],
  ['Catalog', 'Catalog'],
  ['Performance', 'Performance'],
  ['History', 'History'],
  ['Logs', 'Logs'],
  ['Config', /^Config/],
  ['Settings', 'Settings'],
] as const;

test('every sidebar page opens at its heading', async ({ page }) => {
  await openDemo(page);
  const navigation = page.getByRole('complementary', { name: 'Main navigation' });

  for (const [label, heading] of pages) {
    await navigation.getByRole('button', { name: label, exact: true }).click();
    await expect(page.getByRole('heading', { name: heading, level: 1 })).toBeVisible();
  }
});
