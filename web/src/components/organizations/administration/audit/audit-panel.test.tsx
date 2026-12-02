import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { ApiError } from '@/api';

import { mockApi } from '../__tests__/people-test-helpers';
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
    <QueryClientProvider client={client}>
      <AuditPanel login="acme" />
    </QueryClientProvider>
  );
  return userEvent.setup();
}

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe('owner audit history', () => {
  it('uses the v1 server cursor, preserves loaded entries, and explicitly retries a failed page', async () => {
    let nextAttempts = 0;
    const api = mockApi({
      'GET /audit': ({ params }) => {
        if (!params.cursor) return { data: [entry], next_cursor: 'opaque-next' };
        nextAttempts += 1;
        if (nextAttempts === 1) throw new ApiError({ message: 'raw', status: 502 });
        return {
          data: [{ ...entry, id: 3, action: 'organization.administration_confirmed' }],
          next_cursor: null,
        };
      },
    });
    const user = renderAudit();
    expect(await screen.findByText(entry.action)).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Show older events' }));
    await screen.findByRole('alert');
    expect(screen.getByText(entry.action)).toBeInTheDocument();
    expect(nextAttempts).toBe(1);
    await user.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByText('organization.administration_confirmed')).toBeInTheDocument();
    expect(api.to('GET', '/audit').map(call => call.params.cursor)).toEqual([
      undefined,
      'opaque-next',
      'opaque-next',
    ]);
    expect(screen.queryByRole('button', { name: 'Show older events' })).not.toBeInTheDocument();
  });

  it('shows a distinct empty audit history', async () => {
    mockApi({ 'GET /audit': () => ({ data: [], next_cursor: null }) });
    renderAudit();
    expect(await screen.findByText('No audit events recorded yet.')).toBeInTheDocument();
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
    expect(screen.queryByText('No audit events recorded yet.')).not.toBeInTheDocument();
  });

  it('rejects malformed audit responses before rendering entries', async () => {
    mockApi({
      'GET /audit': () => ({ data: [{ ...entry, actor_user_id: 'owner' }], next_cursor: null }),
    });
    renderAudit();
    expect(await screen.findByRole('alert')).toHaveTextContent('Could not load audit history.');
    expect(screen.queryByText(entry.action)).not.toBeInTheDocument();
  });
});
