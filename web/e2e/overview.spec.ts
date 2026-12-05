import { expect, test } from '@playwright/test';

test('overview with no activity names the last recorded day', async ({ page }) => {
  await page.goto('/organizations/acme');
  await expect(page.getByText(/The last recorded activity was on .*2026/)).toBeVisible();
  await expect(page.getByRole('button', { name: /^Show / })).toBeVisible();
});
