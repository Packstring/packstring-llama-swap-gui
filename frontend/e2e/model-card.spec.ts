import { expect, openDemo, test } from './fixtures';

test('a model card can load and unload a model in demo mode', async ({ page }) => {
  await openDemo(page, 'lanes');
  const card = page.getByRole('listitem').filter({ hasText: 'Qwen3 Embedding 0.6B' });

  await card.getByRole('button', { name: 'Load', exact: true }).click();
  await expect(card.getByRole('button', { name: 'Unload', exact: true })).toBeVisible();

  await card.getByRole('button', { name: 'Unload', exact: true }).click();
  await expect(card.getByRole('button', { name: 'Load', exact: true })).toBeVisible();
});
