import type { ReactNode } from 'react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render } from '@testing-library/react';
import { NuqsTestingAdapter } from 'nuqs/adapters/testing';
import { vi } from 'vitest';

import { api, ApiError } from '@/api';
import { SignInProvider } from '@/components/auth';
import { TooltipProvider } from '@/components/ui';

const INSTANT = '2026-12-04T00:00:00Z';

export const reportOrganization = {
  login: 'globex',
  source: 'report' as const,
  reports_enabled: true,
  data_as_of: INSTANT,
  report: {
    status: 'ready',
    error_code: null,
    requested_at: INSTANT,
    finished_at: INSTANT,
    data_as_of: INSTANT,
  },
};

export const noReport = {
  login: 'initech',
  source: 'none' as const,
  reports_enabled: true,
  data_as_of: null,
  report: null,
};

export const missing = new ApiError({
  message: 'not found',
  status: 404,
  code: 'public_data_not_found',
});

export const overview = {
  login: 'globex',
  source: 'report' as const,
  data_as_of: INSTANT,
  from: '2026-11-04T00:00:00Z',
  to: INSTANT,
  repository_count: 30,
  repositories_scanned: 20,
  member_count: 12,
  member_count_capped: true,
  active_contributors: 4,
  counts: {
    commit: 5,
    pr_open: 2,
    pr_merge: 1,
    pr_close_no_merge: 0,
    review: 3,
    review_comment: 0,
    comment: 1,
    issue_open: 0,
    issue_close: 0,
  },
  top_contributors: [{ user_id: 1, user_login: 'ada', event_count: 9 }],
};

export const contributor = {
  rank: 1,
  score: 10,
  counts: { commits: 3, pullRequests: 1, reviews: 2, reviewComments: 0, issues: 1, comments: 4 },
  breakdown: {
    commits: 1,
    pullRequests: 1,
    reviews: 1,
    reviewComments: 0,
    issues: 0,
    comments: 0,
    penalties: 0,
  },
  additions: 12,
  deletions: 3,
  userId: 1,
  userLogin: 'ada',
};

export const pageOf = (rows: unknown[]) => ({
  data: rows,
  page: { page: 1, per_page: 25, total_items: rows.length, total_pages: rows.length ? 1 : 0 },
});

type Handlers = Record<string, unknown>;

// Keys are the path after /v1/public/organizations/{login}; an Error value rejects.
export function mockPublicApi(handlers: Handlers) {
  return vi.spyOn(api, 'request').mockImplementation(async config => {
    const path = (config.url ?? '').replace(/^\/v1\/public\/organizations\/[^/]+/, '');
    const value = handlers[path];
    if (value instanceof Error) throw value;
    if (value === undefined) throw new Error(`unexpected request ${config.url}`);
    return { data: value };
  });
}

export function renderPublic(ui: ReactNode) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <NuqsTestingAdapter hasMemory>
      <QueryClientProvider client={client}>
        <SignInProvider>
          <TooltipProvider>{ui}</TooltipProvider>
        </SignInProvider>
      </QueryClientProvider>
    </NuqsTestingAdapter>
  );
}
