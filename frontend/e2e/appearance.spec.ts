import { expect, openDemo, test } from './fixtures';

test('appearance choices change the theme and persist across reloads', async ({ page }) => {
  await page.emulateMedia({ colorScheme: 'light' });
  await openDemo(page);
  const appearance = page.getByRole('group', { name: 'Appearance' });

  await appearance.getByRole('button', { name: 'Light' }).click();
  await expect(appearance.getByRole('button', { name: 'Light' })).toHaveAttribute('aria-pressed', 'true');
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');

  await appearance.getByRole('button', { name: 'Dark' }).click();
  await expect(appearance.getByRole('button', { name: 'Dark' })).toHaveAttribute('aria-pressed', 'true');
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');

  await appearance.getByRole('button', { name: 'Follow Windows' }).click();
  await expect(appearance.getByRole('button', { name: 'Follow Windows' })).toHaveAttribute('aria-pressed', 'true');
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');

  await appearance.getByRole('button', { name: 'Dark' }).click();
  await page.reload();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  await expect(page.getByRole('group', { name: 'Appearance' }).getByRole('button', { name: 'Dark' })).toHaveAttribute('aria-pressed', 'true');
});

test('text size control changes the displayed size', async ({ page }) => {
  await openDemo(page);
  const textSize = page.getByRole('group', { name: 'Text size' });
  await expect(textSize.getByRole('button', { name: 'Larger text' })).toBeVisible();
  await textSize.getByRole('button', { name: 'Larger text' }).click();
  await expect(textSize.getByRole('button', { name: '110%' })).toBeVisible();
});
