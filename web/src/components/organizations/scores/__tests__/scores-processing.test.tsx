import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { api, ApiError } from '@/api';

import type { SyncStatus } from '../../sync';
import { checkpoint, processing, settled, syncStatus } from '../../sync/__tests__/fixtures';
import { ScoresView } from '../scores-view';
import { daily } from './fixtures';

vi.mock('../../authorization', () => ({ useOwnerAccess: () => ({ data: false, isError: false }) }));

const running = { state: 'running', retry_at: null } as const;
const pendingError = () =>
  new ApiError({ message: 'raw upstream', code: 'scores_pending', status: 503 });
const published = syncStatus().scoring;
const unpublished: SyncStatus['scoring'] = {
  ...published,
  generation: 0,
  scored_generation: 0,
  last_ingested_at: null,
  last_scored_at: null,
  data_as_of: null,
};

interface Script {
  scores: () => unknown;
  sync: () => unknown;
}

function serve(script: Script) {
  const calls = { scores: 0, sync: 0 };
  vi.spyOn(api, 'request').mockImplementation(async config => {
    if (config.url?.endsWith('/presets')) return { data: { data: [] } };
    const kind = config.url?.endsWith('/sync') ? 'sync' : 'scores';
    calls[kind]++;
    const value = script[kind]();
    if (value instanceof Error) throw value;
    return { data: value };
  });
  return calls;
}

function renderScores() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <ScoresView login="acme" />
    </QueryClientProvider>
  );
}

const tick = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));

beforeEach(() => vi.useFakeTimers({ shouldAdvanceTime: true }));
afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

describe('Scores with queue progress', () => {
  it('explains a cold wait with running ingestion, then shows the first published results', async () => {
    let step = 0;
    const calls = serve({
      sync: () => {
        step++;
        if (step === 1) {
          return syncStatus({
            scoring: unpublished,
            processing: processing({
              ingestion: running,
              repositories: { completed: 3, total: 10 },
            }),
          });
        }
        if (step === 2) {
          // A repository checkpoint only: no publication, so scores are not reloaded.
          return syncStatus({
            scoring: unpublished,
            processing: processing({
              ingestion: running,
              repositories: { completed: 6, total: 10 },
            }),
          });
        }
        return syncStatus({
          processing: processing({ ingestion: { state: 'complete', retry_at: null } }),
        });
      },
      scores: () => (step < 3 ? pendingError() : daily),
    });
    renderScores();

    const status = await screen.findByRole('status');
    expect(status).toHaveTextContent(
      'Contribution ingestion is running. No scores have been published yet.'
    );
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    expect(screen.queryByText('raw upstream')).not.toBeInTheDocument();
    expect(screen.getByText(/3 of 10 tracked repositories handled/)).toBeInTheDocument();
    expect(
      screen.queryByText('Scores are not ready yet. Check again after the next update.')
    ).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Check progress again' })).toBeInTheDocument();
    await waitFor(() => expect(calls.scores).toBeGreaterThanOrEqual(2));

    const before = calls.scores;
    await tick(3_000);
    expect(screen.getByText(/6 of 10 tracked repositories handled/)).toBeInTheDocument();
    expect(calls.scores).toBe(before);

    await tick(3_000);
    expect(await screen.findByText('alice')).toBeInTheDocument();
    expect(screen.getByRole('status')).toHaveTextContent('Scores are current.');
    expect(screen.queryByText(/tracked repositories handled/)).not.toBeInTheDocument();
  });

  it('keeps prior results visible while retrying and shows the not-before time', async () => {
    serve({
      scores: () => ({ ...daily, fresh: false, state: { ...daily.state, ingestion_failed: true } }),
      sync: () =>
        syncStatus({
          processing: processing({
            ingestion: { state: 'retrying', retry_at: '2026-12-03T10:30:00+05:30' },
          }),
        }),
    });
    renderScores();
    expect(await screen.findByText('alice')).toBeInTheDocument();
    await waitFor(() => expect(screen.getAllByRole('status')).toHaveLength(1));
    expect(screen.getByRole('status')).toHaveTextContent(
      'Contribution ingestion hit a temporary problem and will retry. The previous attempt failed. The next attempt will not start before 2026-12-03T05:00:00.000Z (UTC). Showing previously published scores.'
    );
    expect(
      screen.queryByText('The last update failed. These scores may be old.')
    ).not.toBeInTheDocument();
    expect(screen.queryByRole('link', { name: 'Review sync status' })).not.toBeInTheDocument();
  });

  it.each([1, 2])('only dates scores from the current generation (published %i)', async scored => {
    const scoring = { ...published, scored_generation: scored };
    const current = scored === scoring.generation;
    serve({
      scores: () => ({ ...daily, fresh: current, state: scoring }),
      sync: () =>
        syncStatus({
          scoring,
          processing: processing({ scoring: current ? settled : running }),
        }),
    });
    renderScores();
    expect(await screen.findByText('alice')).toBeInTheDocument();
    if (current) {
      expect(screen.getByText('Data through Tue, 01 Dec 2026 00:00:00 GMT')).toBeInTheDocument();
    } else {
      expect(screen.queryByText(/Data through/)).not.toBeInTheDocument();
      expect(screen.getByRole('status')).toHaveTextContent('Showing previously published scores.');
    }
  });

  it('offers a status path for stopped work without hiding published results', async () => {
    const calls = serve({
      scores: () => daily,
      sync: () =>
        syncStatus({ processing: processing({ scoring: { state: 'failed', retry_at: null } }) }),
    });
    renderScores();
    expect(await screen.findByRole('link', { name: 'Review sync status' })).toHaveAttribute(
      'href',
      '/organizations/acme/repositories'
    );
    expect(screen.getByRole('status')).toHaveTextContent(
      'Scoring stopped after a failure. Showing previously published scores.'
    );
    expect(screen.getByText('alice')).toBeInTheDocument();
    const settledCalls = calls.sync;
    await tick(30_000);
    expect(calls.sync).toBe(settledCalls);
  });

  it('keeps the generic pending error when processing cannot explain it', async () => {
    serve({
      scores: pendingError,
      sync: () => syncStatus({ processing: processing({ ingestion: settled }) }),
    });
    renderScores();
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Scores are not ready yet. Check again after the next update.'
    );
    expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument();
  });

  it('keeps the generic pending error and retries both reads when the status read fails', async () => {
    const calls = serve({
      scores: pendingError,
      sync: () => new ApiError({ message: 'secret', status: 502 }),
    });
    renderScores();
    expect(await screen.findByRole('alert')).toHaveTextContent('Scores are not ready yet.');
    await waitFor(() => expect(calls.sync).toBe(1));
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    await user.click(screen.getByRole('button', { name: 'Try again' }));
    await waitFor(() => expect(calls.sync).toBe(2));
  });

  it('shows one long repository checkpoint without re-announcing it as the count grows', async () => {
    let step = 0;
    serve({
      scores: pendingError,
      sync: () =>
        syncStatus({
          scoring: unpublished,
          processing: processing({
            ingestion: running,
            active_repositories: [checkpoint({ events_collected: 35_214 + 1_000 * step++ })],
          }),
        }),
    });
    renderScores();

    const status = await screen.findByRole('status');
    const group = screen.getByRole('group', { name: 'Repositories being collected now' });
    expect(group).toHaveTextContent('acme/monolith');
    expect(group).toHaveTextContent('Commits');
    expect(group).toHaveTextContent(`${(35_214).toLocaleString()} events collected`);
    expect(group).toHaveTextContent('Last checkpoint (UTC): 2026-12-03T05:00:00.000Z');
    expect(status).not.toContainElement(group);
    expect(status).toHaveTextContent(
      'Contribution ingestion is running. No scores have been published yet.'
    );

    await tick(3_000);
    await waitFor(() =>
      expect(
        screen.getByRole('group', { name: 'Repositories being collected now' })
      ).toHaveTextContent(`${(36_214).toLocaleString()} events collected`)
    );
    expect(screen.getByRole('status')).toHaveTextContent(
      'Contribution ingestion is running. No scores have been published yet.'
    );
  });

  it('labels partial scores, keeps their rows and checkpoints, then lets final scores replace them', async () => {
    let final = false;
    serve({
      scores: () =>
        final ? { ...daily, provisional: false } : { ...daily, fresh: false, provisional: true },
      sync: () =>
        final
          ? syncStatus({
              scoring: { ...published, generation: 3, scored_generation: 3 },
              processing: processing({ ingestion: { state: 'complete', retry_at: null } }),
            })
          : syncStatus({
              processing: processing({
                ingestion: running,
                active_repositories: [checkpoint()],
              }),
            }),
    });
    renderScores();

    expect(await screen.findByText('alice')).toBeInTheDocument();
    await waitFor(() => expect(screen.getAllByRole('status')).toHaveLength(1));
    expect(screen.getByRole('status')).toHaveTextContent(
      'Contribution ingestion is running. Showing provisional scores built from the data collected so far. Final scores will replace them.'
    );
    expect(screen.getByText('Provisional')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Show scores' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Export CSV' })).toBeDisabled();
    expect(screen.getByRole('status')).not.toHaveTextContent('Showing previously published');
    expect(
      screen.getByRole('group', { name: 'Repositories being collected now' })
    ).toHaveTextContent('acme/monolith');

    final = true;
    await tick(3_000);
    await waitFor(() =>
      expect(screen.getByRole('status')).toHaveTextContent('Scores are current.')
    );
    expect(screen.getByText('alice')).toBeInTheDocument();
    expect(screen.queryByText('Provisional')).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Show scores' })).toBeEnabled();
    expect(screen.getByRole('button', { name: 'Export CSV' })).toBeEnabled();
    expect(screen.queryByText(/provisional scores/)).not.toBeInTheDocument();
    expect(screen.queryByRole('group', { name: 'Repositories being collected now' })).toBeNull();
  });

  it('keeps access recovery for denied cold reads even while work is running', async () => {
    serve({
      scores: () => new ApiError({ message: 'raw', status: 403 }),
      sync: () => syncStatus({ processing: processing({ ingestion: running }) }),
    });
    renderScores();
    expect(await screen.findByRole('alert')).toHaveTextContent('Your access to acme changed.');
    expect(screen.getByRole('link', { name: 'Refresh GitHub access' })).toBeInTheDocument();
    expect(screen.queryByText(/Contribution ingestion is running/)).not.toBeInTheDocument();
  });
});
