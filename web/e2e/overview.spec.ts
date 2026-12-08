import { expect, test } from '@playwright/test';

test('an empty default period widens to the one that holds the last activity', async ({ page }) => {
  await page.goto('/organizations/acme');
  // The fixture's last activity is in March, so 12 months is the smallest period that holds it.
  await expect(page).toHaveURL(/[?&]period=12m\b/);
  await expect(page.getByRole('combobox', { name: 'Period' })).toContainText('12 months');
});

test('a period someone picked is kept and names the last recorded day', async ({ page }) => {
  await page.goto('/organizations/acme?period=7d');
  await expect(page.getByText(/The last recorded activity was on .*2026/)).toBeVisible();
  await expect(page.getByRole('button', { name: /^Show / })).toBeVisible();
  await expect(page).toHaveURL(/[?&]period=7d\b/);
});
