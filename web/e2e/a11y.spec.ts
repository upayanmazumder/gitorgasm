import AxeBuilder from '@axe-core/playwright';
import { expect, test } from '@playwright/test';

const pages = {
  scores: '/organizations/acme/scores',
  overview: '/organizations/acme',
  people: '/organizations/acme/people',
  repositories: '/organizations/acme/repositories',
  publicOverview: '/organizations/globex',
  publicScores: '/organizations/globex/scores',
};

for (const [name, path] of Object.entries(pages)) {
  test(`${name} has no axe violations`, async ({ page }) => {
    await page.goto(path);
    await page.waitForLoadState('networkidle');
    const results = await new AxeBuilder({ page }).analyze();
    // Summarised so a failure names the rule and the node instead of dumping the whole report.
    const summary = results.violations.map(({ id, help, nodes }) => ({
      id,
      help,
      nodes: nodes.map(
        node => `${node.target.join(' ')} :: ${node.failureSummary?.split('\n')[1]?.trim()}`
      ),
    }));
    expect(summary).toEqual([]);
  });
}
