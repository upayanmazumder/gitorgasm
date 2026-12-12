import { focusManager, QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, cleanup, renderHook, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { mockApi, operation, peoplePage, receiptId } from '@/test/helpers/people-test-helpers';
import { ReceiptSource, renderReceipt } from '@/test/helpers/stream-test-helpers';

import { invitationKeys, memberKeys, operationDetailKey, operationKeys, teamKeys } from '../keys';
import { useInvitations } from '../use-invitations';

beforeEach(() => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  ReceiptSource.instances = [];
  vi.stubGlobal('EventSource', ReceiptSource);
  focusManager.setFocused(true);
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  vi.useRealTimers();
  focusManager.setFocused(undefined);
});

async function connected() {
  await waitFor(() => expect(ReceiptSource.instances).toHaveLength(1));
  return ReceiptSource.instances[0];
}

describe('operation receipt stream', () => {
  it('shows bare snapshots, avoids healthy polling, and resumes polling after stream errors', async () => {
    let current = operation();
    const api = mockApi({ 'GET /operations/:id': () => ({ data: current }) });
    renderReceipt(receiptId(1));
    const source = await connected();
    expect(source.url).toBe(
      `/api/v2/organizations/acme/administration/operations/${receiptId(1)}/events`
    );
    current = operation({ status: 'running' });
    await act(() => source.receipt(current));
    expect(screen.getByRole('status')).toHaveTextContent('running');
    const reads = api.to('GET', '/operations/:id').length;
    await act(() => vi.advanceTimersByTimeAsync(9_000));
    expect(api.to('GET', '/operations/:id')).toHaveLength(reads);

    await act(() => source.onerror?.());
    await act(() => vi.advanceTimersByTimeAsync(3_000));
    expect(api.to('GET', '/operations/:id')).toHaveLength(reads + 1);
    await act(() => source.onopen?.());
    await act(() => source.receipt(operation({ status: 'running' })));
    expect(screen.getByRole('status')).toHaveTextContent('running');
    const recovered = api.to('GET', '/operations/:id').length;
    await act(() => vi.advanceTimersByTimeAsync(6_000));
    expect(api.to('GET', '/operations/:id')).toHaveLength(recovered);
  });

  it.each(['unsupported', 'buffered'])('keeps visible 3-second polling when %s', async mode => {
    if (mode === 'unsupported') vi.stubGlobal('EventSource', undefined);
    let reads = 0;
    mockApi({
      'GET /operations/:id': () => ({
        data: operation({ status: ++reads === 1 ? 'queued' : 'completed' }),
      }),
    });
    renderReceipt(receiptId(1));
    await screen.findByText('queued');
    if (mode === 'buffered') {
      const source = await connected();
      await act(() => source.onopen?.());
    }
    await act(() => vi.advanceTimersByTimeAsync(3_000));
    expect(screen.getByRole('status')).toHaveTextContent('completed');
  });

  it('closes an end event and falls back to GET if the current snapshot is still active', async () => {
    let reads = 0;
    mockApi({
      'GET /operations/:id': () => ({
        data: operation({ status: ++reads === 1 ? 'running' : 'completed' }),
      }),
    });
    renderReceipt(receiptId(1));
    const source = await connected();
    await act(() => source.receipt(operation({ status: 'running' })));
    await act(() => source.dispatchEvent(new Event('end')));
    expect(source.close).toHaveBeenCalledTimes(1);
    await act(() => vi.advanceTimersByTimeAsync(3_000));
    await waitFor(() => expect(screen.getByRole('status')).toHaveTextContent('completed'));
  });

  it.each(['ready', 'completed', 'interrupted'] as const)(
    'closes %s receipts and refreshes dependent caches',
    async status => {
      mockApi({ 'GET /operations/:id': () => ({ data: operation() }) });
      const { client } = renderReceipt(receiptId(1));
      const source = await connected();
      const keys = [
        operationKeys.list({ login: 'acme' }),
        memberKeys.list({ login: 'acme' }),
        teamKeys.list({ login: 'acme' }),
        invitationKeys.list({ login: 'acme' }),
      ];
      for (const key of keys) client.setQueryData(key, []);
      await act(() => source.receipt(operation({ status })));
      expect(screen.getByRole('status')).toHaveTextContent(status);
      expect(source.close).toHaveBeenCalled();
      for (const key of keys) expect(client.getQueryState(key)?.isInvalidated).toBe(true);
    }
  );

  it('stores invitation pages under the shared invitation key', async () => {
    mockApi({ 'GET /invitations': () => ({ data: [], ...peoplePage(0) }) });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result } = renderHook(() => useInvitations('acme'), {
      wrapper: ({ children }) => (
        <QueryClientProvider client={client}>{children}</QueryClientProvider>
      ),
    });
    await waitFor(() => expect(result.current.isSuccess).toBe(true));
    expect(client.getQueryState(invitationKeys.list({ login: 'acme' }))?.status).toBe('success');
  });

  it.each(['wrapped', 'mismatched', 'malformed'])(
    'rejects %s receipts without replacing the displayed snapshot',
    async kind => {
      mockApi({ 'GET /operations/:id': () => ({ data: operation() }) });
      renderReceipt(receiptId(1));
      const source = await connected();
      await act(() => {
        if (kind === 'malformed') {
          source.dispatchEvent(new MessageEvent('receipt', { data: '{broken' }));
        } else {
          source.receipt(
            kind === 'wrapped'
              ? { data: operation({ status: 'completed' }) }
              : operation({ id: receiptId(2), status: 'completed' })
          );
        }
      });
      expect(source.close).toHaveBeenCalled();
      expect(screen.getByRole('status')).toHaveTextContent('queued');
      await act(() => source.receipt(operation({ status: 'completed' })));
      expect(screen.getByRole('status')).toHaveTextContent('queued');
    }
  );

  it('disposes streams on receipt changes, backgrounding, and unmount without late cache writes', async () => {
    mockApi({ 'GET /operations/:id': () => ({ data: operation() }) });
    const { client, changeReceipt, unmount } = renderReceipt(receiptId(1));
    const first = await connected();
    changeReceipt(receiptId(2));
    await waitFor(() => expect(first.close).toHaveBeenCalled());
    await waitFor(() => expect(ReceiptSource.instances).toHaveLength(2));
    const second = ReceiptSource.instances[1];
    await act(() => focusManager.setFocused(false));
    expect(second.close).toHaveBeenCalled();
    const before = client.getQueryData(operationDetailKey('acme', receiptId(1)));
    unmount();
    first.receipt(operation({ status: 'completed' }));
    expect(client.getQueryData(operationDetailKey('acme', receiptId(1)))).toEqual(before);
  });
});
