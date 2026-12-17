import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import axe from 'axe-core';
import { describe, expect, it, vi } from 'vitest';

import { renderWithProviders } from '@/test/render';

import { ActivityBreakdown } from '../activity-breakdown';

const zero = {
  commit: 0,
  pr_open: 0,
  pr_merge: 0,
  pr_close_no_merge: 0,
  review: 0,
  review_comment: 0,
  comment: 0,
  issue_open: 0,
  issue_close: 0,
};
const some = { ...zero, commit: 3, review: 1, pr_merge: 4 };

function show(counts = some, search = '') {
  const onUrlUpdate = vi.fn();
  const view = renderWithProviders(<ActivityBreakdown counts={counts} />, { search, onUrlUpdate });
  return { ...view, onUrlUpdate };
}

describe('ActivityBreakdown', () => {
  it('opens on the chart and groups kinds without empty slices', async () => {
    const { container } = show();
    expect(screen.getByRole('button', { name: 'Chart' })).toHaveAttribute('aria-pressed', 'true');
    const table = screen.getByRole('table', { name: 'Contributions by group' });
    const rows = within(table).getAllByRole('row').slice(1);
    expect(rows.map(row => row.textContent)).toEqual([
      'Commits337.5%',
      'Pull requests450.0%',
      'Reviews112.5%',
    ]);
    const results = await axe.run(container, { rules: { 'color-contrast': { enabled: false } } });
    expect(results.violations).toEqual([]);
  });

  it('keeps the view in the URL and shows bars without zero kinds', async () => {
    const { onUrlUpdate } = show();
    await userEvent.setup().click(screen.getByRole('button', { name: 'Bars' }));
    expect(onUrlUpdate).toHaveBeenLastCalledWith(
      expect.objectContaining({ queryString: '?breakdown=bars' })
    );
    expect(screen.getAllByRole('listitem')).toHaveLength(3);
    expect(screen.queryByText('Comments')).not.toBeInTheDocument();
  });

  it('lists every kind in the table, with empty kinds dimmed and last', () => {
    show(some, '?breakdown=table');
    const table = screen.getByRole('table', { name: 'Contributions by type' });
    const rows = within(table).getAllByRole('row').slice(1);
    expect(rows).toHaveLength(Object.keys(zero).length);
    expect(rows.slice(0, 3).map(row => within(row).getAllByRole('cell')[0]!.textContent)).toEqual([
      'Commits',
      'PRs merged',
      'Reviews',
    ]);
    expect(within(table).getByRole('row', { name: /Commits/ })).toHaveTextContent('37.5%');
    expect(within(table).getByText('Comments')).toHaveClass('text-muted-foreground');
    expect(within(table).getByText('PRs merged')).not.toHaveClass('text-muted-foreground');
  });

  it('says when nothing was recorded and shows dashes for shares', () => {
    show(zero);
    expect(screen.getByText('No activity in this period.')).toBeInTheDocument();
  });

  it('shows dashes for shares in the table when nothing was recorded', () => {
    show(zero, '?breakdown=table');
    expect(screen.getAllByText('—')).toHaveLength(Object.keys(zero).length);
  });
});
