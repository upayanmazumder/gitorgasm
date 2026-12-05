import { expect, test } from '@playwright/test';

import { fixtureRequests, watchLongTasks } from './support';

test('scores board stays responsive, auto-applies and paginates', async ({ page }) => {
  const longTasks = await watchLongTasks(page);
  await page.goto('/organizations/acme/scores');
  // Typing before hydration would be replayed over by React; wait for the app to settle.
  await page.waitForLoadState('networkidle');

  const search = page.getByLabel('Find in table');
  await expect(page.locator('tbody tr')).toHaveCount(25);

  // The inputs must take keystrokes while the board is on screen.
  await search.fill('user-0001');
  await expect(search).toHaveValue('user-0001', { timeout: 2_000 });
  await search.fill('');
  await expect(page.locator('tbody tr')).toHaveCount(25);

  await fetch('http://127.0.0.1:3199/__requests', { method: 'DELETE' });
  await page.getByLabel('Period').click();
  await page.getByRole('option', { name: 'Last 7 days' }).click();
  await expect(page.getByText('Filters changed')).toHaveCount(0);
  // Applying also prefetches page 2; only page 1 is the applied query.
  const applied = async () =>
    (await fixtureRequests()).filter(
      r => r.method === 'POST' && r.path.endsWith('/scores/query') && r.query.page === '1'
    ).length;
  await expect.poll(applied).toBe(1);
  expect(await applied()).toBe(1);

  const pagination = page.getByRole('navigation', { name: 'Pagination' });
  await pagination.getByRole('button', { name: 'Next page' }).click();
  await expect(pagination.getByRole('button', { name: 'Page 2' })).toHaveAttribute(
    'aria-current',
    'page'
  );
  await expect(page.getByText(/Showing 26–50 of/)).toBeVisible();

  await page.getByRole('combobox', { name: 'Rows per page' }).click();
  await page.getByRole('option', { name: '100', exact: true }).click();
  await expect(page.locator('tbody tr')).toHaveCount(100);

  expect(await longTasks()).toEqual([]);
});
