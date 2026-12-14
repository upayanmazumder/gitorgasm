import { expect, test, type BrowserContext, type Page } from '@playwright/test';

test('the manifest and icons make the app installable', async ({ request }) => {
  const manifest = await request.get('/manifest.webmanifest');
  expect(manifest.status()).toBe(200);
  const body = await manifest.json();
  expect(body.display).toBe('standalone');
  expect(body.icons).toHaveLength(3);
  const icon = await request.get('/icons/192');
  expect(icon.headers()['content-type']).toBe('image/png');
});

test('a pop-up offers to install the app and opens the browser dialog', async ({ page }) => {
  // Fire the event while the page still loads, before React attaches its listener.
  await page.addInitScript(() => {
    document.addEventListener('DOMContentLoaded', () => {
      const event = Object.assign(new Event('beforeinstallprompt', { cancelable: true }), {
        prompt: async () => {
          (window as unknown as { installPrompted: boolean }).installPrompted = true;
        },
        userChoice: Promise.resolve({ outcome: 'accepted' }),
      });
      window.dispatchEvent(event);
    });
  });
  await page.goto('/organizations');
  await expect(page.getByText('Install Gitorgasm')).toBeVisible();
  await page.getByRole('button', { name: 'Install', exact: true }).click();
  await page.waitForFunction(
    () => (window as unknown as { installPrompted?: boolean }).installPrompted === true
  );
  await expect(page.getByText('Install Gitorgasm')).toBeHidden();
});

test('the bell shows the unread count', async ({ page }) => {
  await page.goto('/organizations');
  await expect(page.getByRole('button', { name: '3 unread notifications' })).toBeVisible();
});

// Loads the overview through the worker, so the page and its API reads are saved for octocat.
async function saveOverview(page: Page) {
  await page.goto('/organizations/acme');
  await page.evaluate(async () => {
    await navigator.serviceWorker.ready;
  });
  // The first load ran before the worker took control; this one goes through it and is saved.
  await page.reload();
  await page.waitForFunction(() => navigator.serviceWorker.controller !== null);
  await expect(page.getByRole('button', { name: '3 unread notifications' })).toBeVisible();
  await page.waitForLoadState('networkidle');
}

async function expectOfflineScreen(page: Page, context: BrowserContext) {
  await context.setOffline(true);
  await page.goto('/organizations/acme');
  await expect(page.getByRole('heading', { name: 'You are offline' })).toBeVisible();
  await context.setOffline(false);
}

test('offline, a visited page renders saved data and an unvisited one says so', async ({
  page,
  context,
}) => {
  await saveOverview(page);

  await context.setOffline(true);
  await page.goto('/organizations/acme/people');
  await expect(page.getByRole('heading', { name: 'You are offline' })).toBeVisible();

  await page.goto('/organizations/acme');
  await expect(page.getByText(/Showing data saved/)).toBeVisible();
  await expect(page.getByRole('button', { name: '3 unread notifications' })).toBeVisible();
  await context.setOffline(false);
});

test('another account on the same device gets none of the last account saved pages', async ({
  page,
  context,
  baseURL,
}) => {
  await saveOverview(page);
  // OAuth replaced the session without a sign-out: the cookie now names user 2.
  await context.addCookies([{ name: 'fixture_user', value: '2', url: baseURL! }]);
  await page.reload();
  await page.waitForLoadState('networkidle');
  await expectOfflineScreen(page, context);
});

test('a read slower than the offline timeout still arrives when nothing is saved', async ({
  page,
  context,
  baseURL,
}) => {
  await page.goto('/organizations');
  await page.evaluate(async () => {
    await navigator.serviceWorker.ready;
  });
  await context.addCookies([{ name: 'fixture_slow', value: '1', url: baseURL! }]);
  await page.reload();
  await page.waitForFunction(() => navigator.serviceWorker.controller !== null);
  await expect(page.getByRole('button', { name: '3 unread notifications' })).toBeVisible({
    timeout: 15_000,
  });
});

test('a slow /me from the previous account never takes over the saved data', async ({
  page,
  context,
  baseURL,
}) => {
  await saveOverview(page);
  // Account A asks for /me from a second tab; the answer lands only after B has signed in.
  await context.addCookies([{ name: 'fixture_slow_me', value: '1', url: baseURL! }]);
  const other = await context.newPage();
  await other.goto('/offline');
  await other.evaluate(() => {
    void fetch('/api/v1/me');
  });
  await other.waitForTimeout(300);
  await context.clearCookies({ name: 'fixture_slow_me' });

  await page.goto('/api/v1/auth/login');
  await context.addCookies([{ name: 'fixture_user', value: '2', url: baseURL! }]);
  await page.goto('/organizations/acme');
  await page.waitForLoadState('networkidle');
  // Let A's late answer arrive and be handled.
  await page.waitForTimeout(7_000);

  // A stale answer that took ownership would have cleared B's saved pages and saved A's identity.
  const savedLogin = await page.evaluate(async () => {
    const saved = await caches.match('/api/v1/me', { cacheName: 'gitorgasm-data-v1' });
    const body: unknown = saved ? await saved.json() : null;
    return body && typeof body === 'object' && 'login' in body ? String(body.login) : null;
  });
  expect(savedLogin).toBe('user-2');
  await context.setOffline(true);
  await page.goto('/organizations/acme');
  await expect(page.getByRole('heading', { name: 'You are offline' })).toBeHidden();
  await expect(page.getByText(/Showing data saved/)).toBeVisible();
  await context.setOffline(false);
});

test('starting a sign-in clears the saved pages', async ({ page, context }) => {
  await saveOverview(page);
  await page.goto('/api/v1/auth/login');
  await expectOfflineScreen(page, context);
});
