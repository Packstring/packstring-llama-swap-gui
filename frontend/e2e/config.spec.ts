import { expect, openDemo, test } from './fixtures';

test('config changes are reviewed in a diff before saving', async ({ page }) => {
  await openDemo(page, 'config');
  await expect(page.getByText('C:\\Packstring\\config.yaml', { exact: true }).first()).toBeVisible();
  // CodeMirror's own content element is the text box inside the labelled region.
  const editor = page.getByRole('region', { name: 'Configuration editor' }).getByRole('textbox');
  await expect(editor).toBeVisible();
  await editor.click();
  await editor.press('Control+End');
  await editor.press('Enter');
  await editor.pressSequentially('# e2e preview');

  const save = page.getByRole('button', { name: 'Save', exact: true });
  await expect(save).toBeEnabled();
  await save.click();
  const dialog = page.getByRole('dialog', { name: 'Review config changes' });
  await expect(dialog).toBeVisible();
  await expect(dialog.getByRole('region', { name: 'Configuration diff' })).toBeVisible();
  await expect(dialog.getByText('# e2e preview', { exact: true })).toBeVisible();

  await dialog.getByRole('button', { name: 'Save', exact: true }).click();
  const guard = page.getByRole('alertdialog');
  await expect(guard).toBeVisible();
  await guard.getByRole('button', { name: 'Save now' }).click();
  await expect(page.getByText('Saved: llama-swap reloads automatically')).toBeVisible();
});
