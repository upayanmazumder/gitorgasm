import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { api, ApiError } from '@/api';

import { RepositoryDirectory } from '../repository-directory';

interface Params {
  q: string;
  cursor?: string;
}

function repository(name: string) {
  return {
    github_id: [...name].reduce((sum, char) => sum + char.charCodeAt(0), 1),
    name,
    full_name: `acme/${name}`,
    description: null,
    private: false,
    fork: false,
    archived: false,
    visibility: 'public',
    default_branch: 'main',
    language: 'Go',
    stargazers: 1,
    pushed_at: null,
    synced_at: '2026-12-01T00:00:00Z',
  };
}

function page(names: string[], next: string | null = null) {
  return { data: names.map(repository), next_cursor: next };
}

type Handler = (params: Params, login: string) => unknown | Promise<unknown>;

function mockRepositories(handler: Handler) {
  return vi.spyOn(api, 'request').mockImplementation(async config => {
    const login = decodeURIComponent(config.url?.split('/')[3] ?? '');
    return { data: await handler(config.params as Params, login) };
  });
}

function directory(login: string) {
  return (
    <QueryClientProvider client={client}>
      <RepositoryDirectory login={login} status={undefined} />
    </QueryClientProvider>
  );
}

let client: QueryClient;
function setup(login = 'acme') {
  const view = render(directory(login));
  const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
  return { ...view, user, rerender: (next: string) => view.rerender(directory(next)) };
}

beforeEach(() => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
});

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

describe('RepositoryDirectory search', () => {
  it('sends one committed search after typing pauses and keeps rows and focus', async () => {
    const pending = Promise.withResolvers<unknown>();
    const spy = mockRepositories(params => (params.q ? pending.promise : page(['alpha'])));
    const { user } = setup();
    await screen.findByText('acme/alpha');

    const input = screen.getByRole('searchbox', { name: 'Search repositories' });
    await user.type(input, 'abcde');
    expect(input).toHaveValue('abcde');
    expect(spy).toHaveBeenCalledTimes(1);
    expect(screen.getByRole('status')).toHaveTextContent('Updating');

    await act(() => vi.advanceTimersByTimeAsync(200));
    expect(spy).toHaveBeenCalledTimes(1);
    await act(() => vi.advanceTimersByTimeAsync(150));
    await waitFor(() => expect(spy).toHaveBeenCalledTimes(2));
    expect(spy.mock.calls[1]?.[0].params).toMatchObject({ q: 'abcde' });
    expect(screen.getByText('acme/alpha')).toBeInTheDocument();
    expect(input).toHaveFocus();

    await act(async () => pending.resolve(page(['abcdef'])));
    await screen.findByText('acme/abcdef');
    expect(screen.queryByText('acme/alpha')).not.toBeInTheDocument();
    expect(screen.queryByRole('status')).not.toBeInTheDocument();
  });

  it('resets the cursor with the committed search and disables paging while updating', async () => {
    const pending = Promise.withResolvers<unknown>();
    const spy = mockRepositories(params => {
      if (params.q) return pending.promise;
      return params.cursor ? page(['bravo'], 'c2') : page(['alpha'], 'c1');
    });
    const { user } = setup();
    await user.click(await screen.findByRole('button', { name: 'Next page' }));
    await screen.findByText('acme/bravo');
    expect(spy.mock.calls.at(-1)?.[0].params).toMatchObject({ cursor: 'c1' });

    const input = screen.getByRole('searchbox', { name: 'Search repositories' });
    await user.type(input, 'z');
    expect(screen.getByRole('button', { name: 'Next page' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'First page' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Clear search' })).toBeEnabled();

    await act(() => vi.advanceTimersByTimeAsync(300));
    await waitFor(() => expect(spy.mock.calls.at(-1)?.[0].params).toMatchObject({ q: 'z' }));
    expect(spy.mock.calls.at(-1)?.[0].params).not.toHaveProperty('cursor');
    // The previous query's cursor is never usable for the new search.
    expect(screen.getByText('acme/bravo')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Next page' })).toBeDisabled();
    expect(
      spy.mock.calls.filter(([config]) => (config.params as Params).cursor === 'c2')
    ).toHaveLength(0);

    await act(async () => pending.resolve(page(['zulu'], 'c9')));
    await screen.findByText('acme/zulu');
    expect(screen.getByRole('button', { name: 'Next page' })).toBeEnabled();
  });

  it('describes the committed search when nothing matches', async () => {
    mockRepositories(params => (params.q ? page([]) : page(['alpha'])));
    const { user } = setup();
    await screen.findByText('acme/alpha');
    await user.type(screen.getByRole('searchbox', { name: 'Search repositories' }), 'nope');
    expect(screen.queryByText('No repositories match')).toBeNull();
    await act(() => vi.advanceTimersByTimeAsync(300));
    await screen.findByRole('heading', { name: 'No repositories match' });
  });

  it('says when a later page is empty', async () => {
    mockRepositories(params => (params.cursor ? page([]) : page(['alpha'], 'c1')));
    const { user } = setup();
    await user.click(await screen.findByRole('button', { name: 'Next page' }));
    await screen.findByRole('heading', { name: "That's the last page." });
    expect(screen.getByRole('button', { name: 'First page' })).toBeEnabled();
  });

  it('shows repository rows with GitHub links and times', async () => {
    mockRepositories(() => page(['alpha']));
    setup();
    const link = await screen.findByRole('link', { name: 'Open acme/alpha on GitHub' });
    expect(link).toHaveAttribute('href', 'https://github.com/acme/alpha');
    expect(screen.getByRole('columnheader', { name: 'Last push' })).toBeInTheDocument();
    expect(screen.getByText('Not reported')).toBeInTheDocument();
    expect(document.querySelector('time')).toHaveAttribute('datetime', '2026-12-01T00:00:00.000Z');
  });

  it('resets immediately and cancels the pending commit', async () => {
    const spy = mockRepositories(() => page(['alpha']));
    const { user } = setup();
    await screen.findByText('acme/alpha');
    const input = screen.getByRole('searchbox', { name: 'Search repositories' });
    await user.type(input, 'abc');
    await user.click(screen.getByRole('button', { name: 'Clear search' }));
    expect(input).toHaveValue('');
    await act(() => vi.advanceTimersByTimeAsync(1_000));
    expect(spy).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole('button', { name: 'Clear search' })).toBeNull();
  });

  it('cancels the pending commit on unmount', async () => {
    const spy = mockRepositories(() => page(['alpha']));
    const { user, unmount } = setup();
    await screen.findByText('acme/alpha');
    await user.type(screen.getByRole('searchbox', { name: 'Search repositories' }), 'abc');
    unmount();
    await act(() => vi.advanceTimersByTimeAsync(1_000));
    expect(spy).toHaveBeenCalledTimes(1);
  });

  it('never shows another organization’s rows while loading a new one', async () => {
    const pending = Promise.withResolvers<unknown>();
    mockRepositories((_params, login) => (login === 'other' ? pending.promise : page(['alpha'])));
    const { rerender } = setup('acme');
    await screen.findByText('acme/alpha');
    rerender('other');
    expect(screen.queryByText('acme/alpha')).not.toBeInTheDocument();
    expect(screen.getByRole('status', { name: 'Loading' })).toBeInTheDocument();
    await act(async () => pending.resolve(page(['gamma'])));
    await screen.findByText('acme/gamma');
  });

  it('hides rows and offers recovery when the query fails', async () => {
    mockRepositories(() => {
      throw new ApiError({ message: 'secret upstream text', status: 404 });
    });
    setup();
    expect(await screen.findByRole('alert')).toHaveTextContent('Your access to acme changed.');
    expect(screen.getByRole('link', { name: 'Refresh GitHub access' })).toHaveAttribute(
      'href',
      '/api/v1/auth/login'
    );
    expect(screen.queryByText('secret upstream text')).not.toBeInTheDocument();
  });
});
