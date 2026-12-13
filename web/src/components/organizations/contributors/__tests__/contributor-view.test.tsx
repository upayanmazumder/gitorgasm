import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import { NuqsTestingAdapter } from 'nuqs/adapters/testing';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { api } from '@/api';
import { unhandled } from '@/test/unhandled';

import { ContributorView } from '../contributor-view';

const state = {
  generation: 1,
  scored_generation: 1,
  last_ingested_at: '2026-12-01T00:00:00Z',
  last_scored_at: '2026-12-01T00:00:00Z',
  ingestion_failed: false,
  input_version: 1,
  data_as_of: '2026-12-01T00:00:00Z',
  pending_work: false,
  fresh: true,
  pending: false,
};
const counts = {
  commit: 2,
  pr_open: 0,
  pr_merge: 0,
  pr_close_no_merge: 0,
  review: 0,
  review_comment: 0,
  comment: 0,
  issue_open: 0,
  issue_close: 0,
};
const contributor = {
  user_id: 9,
  user_login: 'alice',
  from: '2008-01-01T00:00:00Z',
  to: '2026-12-01T00:00:00Z',
  counts,
  additions: 3,
  deletions: 1,
  state,
  repositories: {
    data: [
      { repository_id: 1, name: 'api', full_name: 'acme/api', counts, additions: 3, deletions: 1 },
    ],
    page: { page: 1, per_page: 25, total_items: 1, total_pages: 1 },
  },
  last_activity_at: '2026-11-20T12:00:00Z',
};
const heatmap = {
  from: '2026-11-19T00:00:00Z',
  to: '2026-11-21T00:00:00Z',
  state,
  days: [
    { date: '2026-11-19', count: 0 },
    { date: '2026-11-20', count: 2 },
  ],
};

afterEach(() => vi.restoreAllMocks());

function renderView(search: string) {
  vi.spyOn(api, 'request').mockImplementation(async config => {
    if (config.url === '/v1/organizations/acme/contributors/9') return { data: contributor };
    if (config.url === '/v1/organizations/acme/contributors/9/heatmap') return { data: heatmap };
    return unhandled(config);
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <NuqsTestingAdapter searchParams={search}>
      <QueryClientProvider client={client}>
        <ContributorView login="acme" userID="9" />
      </QueryClientProvider>
    </NuqsTestingAdapter>
  );
}

describe('ContributorView', () => {
  it('names the person, links to GitHub and states the all-time window plainly', async () => {
    renderView('?period=all');
    expect(await screen.findByRole('heading', { level: 1, name: 'alice' })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: /View on GitHub/ })).toHaveAttribute(
      'href',
      'https://github.com/alice'
    );
    expect(screen.queryByRole('link', { name: 'Back to analytics' })).not.toBeInTheDocument();
    // The period select also reads All time; the header meta is the other one.
    const labels = screen.getAllByText('All time').filter(el => !el.closest('[role="combobox"]'));
    expect(labels).toHaveLength(1);
    expect(screen.queryByText(/2008/)).not.toBeInTheDocument();
    expect(screen.getByText(/^Last recorded activity/)).toBeInTheDocument();
    const repo = screen.getByRole('link', { name: 'Open acme/api on GitHub' });
    expect(repo).toHaveTextContent('api');
    expect(repo).toHaveAttribute('title', 'acme/api');
  });
});
