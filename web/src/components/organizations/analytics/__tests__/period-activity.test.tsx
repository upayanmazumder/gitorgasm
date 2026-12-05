import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { NuqsTestingAdapter, type OnUrlUpdateFunction } from 'nuqs/adapters/testing';
import { describe, expect, it, vi } from 'vitest';

import { syncStatus } from '../../sync/__tests__/fixtures';
import type { Overview } from '../data';
import { PeriodActivity } from '../period-activity';

const counts = {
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

const overview: Overview = {
  state: {
    ...syncStatus().scoring,
    data_as_of: '2026-12-01T00:00:00Z',
    fresh: true,
    pending: false,
  },
  from: '2026-11-01T00:00:00Z',
  to: '2026-12-01T00:00:00Z',
  repository_count: 1,
  member_count: 1,
  team_count: 0,
  active_contributors: 0,
  counts,
  top_contributors: [],
  last_activity_at: '2026-10-20T00:00:00Z',
};

describe('PeriodActivity', () => {
  it('offers the smallest period that contains the last activity', async () => {
    const onUrlUpdate = vi.fn<OnUrlUpdateFunction>();
    render(
      <NuqsTestingAdapter onUrlUpdate={onUrlUpdate}>
        <PeriodActivity overview={overview} period="30d" />
      </NuqsTestingAdapter>
    );
    expect(
      screen.getByText(/^No activity in the last 30 days\. The last recorded activity was on/)
    ).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Show 90 days' }));
    expect(onUrlUpdate.mock.calls[0][0].searchParams.get('period')).toBe('90d');
  });

  it('keeps the chart when nothing was ever recorded', () => {
    render(
      <NuqsTestingAdapter>
        <PeriodActivity overview={{ ...overview, last_activity_at: null }} period="30d" />
      </NuqsTestingAdapter>
    );
    expect(screen.queryByRole('button')).not.toBeInTheDocument();
  });
});
