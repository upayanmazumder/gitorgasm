import type { Page } from '@playwright/test';

const FIXTURE = 'http://127.0.0.1:3199';

export async function fixtureRequests(): Promise<
  { method: string; path: string; query: Record<string, string> }[]
> {
  return (await fetch(`${FIXTURE}/__requests`)).json();
}

// Records main-thread tasks longer than 200 ms; the dead-input bug showed up as a 38 s task.
export async function watchLongTasks(page: Page) {
  await page.addInitScript(() => {
    const tasks: number[] = [];
    Object.assign(window, { __longTasks: tasks });
    new PerformanceObserver(list => {
      for (const entry of list.getEntries()) tasks.push(entry.duration);
    }).observe({ entryTypes: ['longtask'] });
  });
  return async () =>
    (
      await page.evaluate(() => (window as unknown as { __longTasks: number[] }).__longTasks)
    ).filter(duration => duration > 200);
}
