import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { api, ApiError } from '@/api';

import { ScoresView } from '../scores-view';
import { daily } from './fixtures';

vi.mock('../../authorization', () => ({ useOwnerAccess: () => ({ data: false, isError: false }) }));
vi.mock('../../sync/use-sync-status', () => ({
  useSyncStatus: () => ({ data: undefined }),
  syncKeys: { detail: (login: string) => ['organization-sync', login] },
}));
afterEach(() => vi.restoreAllMocks());

function renderScores() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <ScoresView login="acme" />
    </QueryClientProvider>
  );
  return client;
}

describe('ScoresView', () => {
  it('offers explicit retry when daily scores are unreachable', async () => {
    const retried = Promise.withResolvers<{ data: typeof daily }>();
    let scoreCalls = 0;
    vi.spyOn(api, 'request').mockImplementation(async config => {
      if (config.url?.endsWith('/presets')) return { data: { data: [] } };
      if (++scoreCalls === 1) throw new ApiError({ message: 'Bad gateway', status: 502 });
      return retried.promise;
    });
    renderScores();
    const retry = await screen.findByRole('button', { name: 'Try again' });
    expect(screen.getByRole('button', { name: 'Show scores' })).toBeDisabled();
    await userEvent.setup().click(retry);
    expect(screen.queryByRole('button', { name: 'Try again' })).not.toBeInTheDocument();
    retried.resolve({ data: daily });
    await waitFor(() => expect(screen.getByRole('button', { name: 'Show scores' })).toBeEnabled());
  });

  it('exposes all boards, stable contributor links, details, and no nonowner mutations', async () => {
    vi.spyOn(api, 'request').mockImplementation(async config => ({
      data: config.url?.endsWith('/presets') ? { data: [] } : daily,
    }));
    renderScores();
    expect(await screen.findByRole('link', { name: 'alice' })).toHaveAttribute(
      'href',
      '/organizations/acme/contributors/9'
    );
    expect(screen.getByRole('link', { name: 'Scores' })).toHaveAttribute('aria-current', 'page');
    expect(screen.queryByRole('button', { name: 'Save preset' })).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Export scoring options' })).toBeEnabled();
    await userEvent.setup().selectOptions(screen.getByLabelText('Score table'), 'teams');
    expect(screen.getByText('Empty team')).toBeInTheDocument();
    expect(screen.getByText('0 members')).toBeInTheDocument();
    expect(screen.getByText('12')).toBeInTheDocument();
    await userEvent.setup().selectOptions(screen.getByLabelText('Score table'), 'repositories');
    expect(screen.getByText('acme/api')).toBeInTheDocument();
  });

  it('keeps a custom result during another calculation and after it fails', async () => {
    const pending = Promise.withResolvers<never>();
    const custom = {
      ...daily,
      data: {
        ...daily.data,
        contributors: [{ ...daily.data.contributors[0]!, userId: 6, userLogin: 'bob' }],
      },
    };
    let calculations = 0;
    vi.spyOn(api, 'request').mockImplementation(async config => {
      if (config.url?.endsWith('/presets')) return { data: { data: [] } };
      if (config.url?.endsWith('/query'))
        return ++calculations === 1 ? { data: custom } : pending.promise;
      return { data: daily };
    });
    renderScores();
    await screen.findByRole('link', { name: 'alice' });
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'Show scores' }));
    await screen.findByRole('link', { name: 'bob' });
    await user.click(screen.getByRole('button', { name: 'Show scores' }));
    expect(screen.getByRole('link', { name: 'bob' })).toBeInTheDocument();
    pending.reject(new ApiError({ message: 'pending', code: 'scores_pending', status: 503 }));
    expect(await screen.findByRole('alert')).toHaveTextContent(/not ready yet/);
    expect(screen.getByRole('link', { name: 'bob' })).toBeInTheDocument();
  });

  it('uses current form query and selected board for server CSV and surfaces its error', async () => {
    const spy = vi.spyOn(api, 'request').mockImplementation(async config => {
      if (config.url?.endsWith('/presets')) return { data: { data: [] } };
      if (config.url?.endsWith('/export'))
        throw new ApiError({ message: 'busy', code: 'scores_busy', status: 503 });
      return { data: daily };
    });
    renderScores();
    await screen.findByRole('link', { name: 'alice' });
    const user = userEvent.setup();
    await user.type(screen.getByLabelText('Repository (full name)'), 'acme/frontend');
    await user.selectOptions(screen.getByLabelText('Score table'), 'teams');
    await user.click(screen.getByRole('button', { name: 'Export CSV' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(/Scoring is busy/);
    expect(spy).toHaveBeenCalledWith(
      expect.objectContaining({
        method: 'POST',
        url: '/v1/organizations/acme/scores/export',
        params: { view: 'teams' },
        data: expect.objectContaining({
          filter: expect.objectContaining({ repositories: ['acme/frontend'] }),
        }),
        responseType: 'blob',
      })
    );
  });
});
