import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { NuqsTestingAdapter } from 'nuqs/adapters/testing';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { ApiError } from '@/api';

import { mockApi, pageOf } from '../__tests__/people-test-helpers';
import { AuditPanel } from './audit-panel';

const entry = {
  id: 4,
  occurred_at: '2026-11-03T10:00:00Z',
  actor_user_id: 7,
  action: 'organization.administration_requested',
  target: 'administration_operation:receipt',
  metadata: { kind: 'team_create', target_count: 1 },
  request_id: 'request-4',
};

function renderAudit() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <NuqsTestingAdapter hasMemory>
      <QueryClientProvider client={client}>
        <AuditPanel login="acme" />
      </QueryClientProvider>
    </NuqsTestingAdapter>
  );
  return userEvent.setup();
}

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe('owner audit history', () => {
  it('sends page params, pages on request, and explicitly retries a failed page', async () => {
    let secondAttempts = 0;
    const api = mockApi({
      'GET /audit': ({ params }) => {
        if (params.page !== 2) {
          return {
            data: [entry],
            page: { page: 1, per_page: 25, total_items: 26, total_pages: 2 },
          };
        }
        secondAttempts += 1;
        if (secondAttempts === 1) throw new ApiError({ message: 'raw', status: 502 });
        return {
          data: [{ ...entry, id: 3, action: 'organization.administration_confirmed' }],
          page: { page: 2, per_page: 25, total_items: 26, total_pages: 2 },
        };
      },
    });
    const user = renderAudit();
    expect(await screen.findByText(entry.action)).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Next page' }));
    await screen.findByRole('alert');
    expect(secondAttempts).toBe(1);
    await user.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByText('organization.administration_confirmed')).toBeInTheDocument();
    expect(api.to('GET', '/audit').map(call => call.params)).toEqual([
      { page: 1, per_page: 25 },
      { page: 2, per_page: 25 },
      { page: 2, per_page: 25 },
    ]);
  });

  it('shows a distinct empty audit history', async () => {
    mockApi({ 'GET /audit': () => ({ data: [], ...pageOf(0) }) });
    renderAudit();
    expect(await screen.findByText('No audit events yet.')).toBeInTheDocument();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  });

  it('reports access loss without inferring that the viewer is not an Owner', async () => {
    mockApi({
      'GET /audit': () => {
        throw new ApiError({ message: 'raw', status: 403 });
      },
    });
    renderAudit();
    expect(await screen.findByRole('alert')).toHaveTextContent('Your access to acme changed.');
    expect(screen.queryByText(/not an Owner/i)).not.toBeInTheDocument();
    expect(screen.queryByText('No audit events yet.')).not.toBeInTheDocument();
  });

  it('rejects malformed audit responses before rendering entries', async () => {
    mockApi({
      'GET /audit': () => ({ data: [{ ...entry, actor_user_id: 'owner' }], ...pageOf(1) }),
    });
    renderAudit();
    expect(await screen.findByRole('alert')).toHaveTextContent('Could not load audit history.');
    expect(screen.queryByText(entry.action)).not.toBeInTheDocument();
  });
});
