import { focusManager } from '@tanstack/react-query';
import { screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { ApiError } from '@/api';
import {
  confirmInvite,
  mockApi,
  operation,
  pageOf,
  receiptId,
  renderPeople,
} from '@/test/helpers/people-test-helpers';

afterEach(() => {
  vi.restoreAllMocks();
  vi.useRealTimers();
  focusManager.setFocused(undefined);
});

describe('enqueue outcomes', () => {
  it('keeps the same key and body after an uncertain response and never retries on its own', async () => {
    let attempts = 0;
    const api = mockApi({
      'POST /operations': () => {
        attempts += 1;
        if (attempts === 1) throw new ApiError({ message: 'Network Error', code: 'ERR_NETWORK' });
        return { data: operation({ mode: 'plan' }) };
      },
      'GET /operations/:id': () => ({ data: operation({ mode: 'plan' }) }),
    });
    const { user } = renderPeople();
    await confirmInvite(user);

    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent('Request status unknown');
    expect(alert).not.toHaveTextContent(/failed|succeeded/i);
    await waitFor(() => expect(alert).toHaveFocus());
    expect(api.to('POST', '/operations')).toHaveLength(1);

    await user.click(screen.getByRole('button', { name: 'Send the same request again' }));

    await waitFor(() => expect(api.to('POST', '/operations')).toHaveLength(2));
    const [first, second] = api.to('POST', '/operations');
    expect(second.headers['Idempotency-Key']).toBe(first.headers['Idempotency-Key']);
    expect(second.data).toEqual(first.data);
    expect(await screen.findByRole('heading', { name: 'Request progress' })).toBeInTheDocument();
  });

  it('refetches the first page when Try again follows a failed check of recent requests', async () => {
    let lists = 0;
    const first = { ...operation(), results: undefined };
    const second = {
      ...operation({ id: receiptId(2), kind: 'organization_role', role: 'admin' }),
      results: undefined,
    };
    const api = mockApi({
      'POST /operations': () => {
        throw new ApiError({ message: 'Network Error', code: 'ERR_NETWORK' });
      },
      'GET /operations': () => {
        lists += 1;
        // The first read loads one page. The check that follows the lost response fails.
        if (lists === 2) throw new ApiError({ message: 'raw', status: 502 });
        return { data: lists === 1 ? [first] : [second, first], ...pageOf(1) };
      },
    });
    const { user } = renderPeople({ search: '?tab=requests' });
    await screen.findByRole('link', { name: /Invite to organization/ });
    await confirmInvite(user);
    await screen.findByText('Request status unknown');

    await user.click(screen.getByRole('button', { name: 'Check recent requests' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    const retry = await screen.findByRole('button', { name: 'Try again' });
    expect(screen.getAllByRole('link', { name: /Invite to organization/ })).toHaveLength(1);

    await user.click(retry);

    expect(
      await screen.findByRole('link', { name: /Change role to Organization owner/ })
    ).toBeInTheDocument();
    expect(api.to('GET', '/operations')).toHaveLength(3);
    expect(screen.queryByRole('button', { name: 'Try again' })).not.toBeInTheDocument();
  });
});
