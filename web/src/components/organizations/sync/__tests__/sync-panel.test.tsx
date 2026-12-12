import type { ReactNode } from 'react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { api } from '@/api';
import { processing, syncStatus } from '@/test/fixtures/sync';

import type { SyncStatus } from '../schemas';
import { SyncPanel } from '../sync-panel';
import type { SyncStatusQuery } from '../use-sync-status';

function queryFor(data: SyncStatus): SyncStatusQuery {
  return {
    data,
    error: null,
    isError: false,
    isPending: false,
    isFetching: false,
    refetch: vi.fn(),
  } as unknown as SyncStatusQuery;
}

function show(status: SyncStatus, size?: 'full' | 'compact') {
  const client = new QueryClient();
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  return render(<SyncPanel login="acme" query={queryFor(status)} size={size} />, { wrapper });
}

const collecting = syncStatus({
  processing: processing({
    ingestion: { state: 'running', retry_at: null },
    repositories: { completed: 12, total: 40 },
  }),
});

afterEach(() => vi.restoreAllMocks());

describe('SyncPanel', () => {
  it('shows the full card with summary, and working progress', () => {
    show(collecting);
    expect(screen.getByRole('region', { name: 'Data sync' })).toBeInTheDocument();
    expect(screen.getByText('Repositories')).toBeInTheDocument();
    expect(screen.getByText('Data up to')).toBeInTheDocument();
    expect(screen.getByRole('status')).toHaveTextContent('Collecting activity from GitHub.');
    expect(screen.getByText('12 of 40')).toBeInTheDocument();
    expect(screen.queryByText(/Data version/)).not.toBeInTheDocument();
  });

  it('keeps the compact view to one status line and the summary', () => {
    show(collecting, 'compact');
    expect(screen.queryByRole('region')).not.toBeInTheDocument();
    expect(screen.queryByRole('status')).not.toBeInTheDocument();
    expect(screen.getByText('Collecting activity')).toBeInTheDocument();
    expect(screen.getByText('12 of 40 repositories done.')).toBeInTheDocument();
    expect(screen.queryByText(/Data version/)).not.toBeInTheDocument();
  });

  it('queues a sync and confirms it in a notice', async () => {
    const user = userEvent.setup();
    vi.spyOn(api, 'request').mockResolvedValue({ data: { job_id: 7, duplicate: false } });
    show(syncStatus());
    await user.click(screen.getByRole('button', { name: 'Sync now' }));
    expect(await screen.findByText('Sync queued.')).toBeInTheDocument();
  });

  it('disables Sync now inside the 24-hour gap and says when it ends', () => {
    show(syncStatus({ next_sync_at: '2099-01-02T00:00:00Z' }));
    expect(screen.getByRole('button', { name: 'Sync now' })).toBeDisabled();
    expect(screen.getByText(/Synced recently\. You can sync again/)).toBeInTheDocument();
  });

  it('allows Sync now once the gap has passed or no gap is reported', () => {
    show(syncStatus({ next_sync_at: '2020-01-02T00:00:00Z' }));
    expect(screen.getByRole('button', { name: 'Sync now' })).toBeEnabled();
    expect(screen.queryByText(/Synced recently/)).not.toBeInTheDocument();
  });

  it('disables Sync now while a sync runs', () => {
    show(syncStatus({ state: 'running' }));
    expect(screen.getByRole('button', { name: 'Syncing…' })).toBeDisabled();
  });
});
