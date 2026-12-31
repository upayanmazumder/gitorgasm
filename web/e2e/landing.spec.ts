import { expect, test } from '@playwright/test';

for (const [width, height] of [
  [320, 568],
  [375, 667],
  [390, 844],
  [1024, 768],
  [1280, 800],
  [1366, 650],
  [1440, 900],
]) {
  test(`landing controls fit at ${width}×${height}`, async ({ page }) => {
    await page.setViewportSize({ width, height });
    await page.goto('/');
    const nav = page.getByRole('navigation', { name: 'Main navigation' });
    await expect(nav.getByRole('link', { name: 'Open dashboard' })).toBeInViewport({ ratio: 1 });
    await page.evaluate(() => document.fonts.ready);
    const cards = page.locator('[data-surface-tone]');
    await expect(cards).toHaveCount(4);
    await expect
      .poll(() =>
        cards.evaluateAll(
          items => items.filter(item => item.scrollHeight > item.clientHeight + 1).length
        )
      )
      .toBe(0);

    await page.getByRole('button', { name: 'Hop the Gitorgasm cat companion' }).focus();
    await page.keyboard.press('Tab');
    const slider = page.getByRole('slider', { name: /Points per code review/ });
    await expect(slider).toBeFocused();
    await expect(slider).toBeInViewport({ ratio: 1 });
    await page.keyboard.press('ArrowRight');
    await expect(page.getByText('108', { exact: true })).toBeVisible();
    await expect(page.getByText('108', { exact: true })).toBeInViewport();
  });
}

test('reduced motion keeps each capability in reading order', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.goto('/');
  await expect(page.getByRole('navigation').getByText('Open dashboard')).toBeVisible();
  const cards = page.locator('[data-surface-tone]');
  await expect(cards).toHaveCount(4);
  const bounds = await cards.evaluateAll(items =>
    items.map(item => item.getBoundingClientRect().toJSON())
  );
  for (const [index, card] of bounds.slice(1).entries()) {
    expect(card.top).toBeGreaterThanOrEqual(bounds[index].bottom);
  }
});
