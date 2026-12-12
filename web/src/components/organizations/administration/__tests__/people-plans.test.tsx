import { screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { ApiError } from '@/api';
import { mockApi, operation, receiptId, renderPeople } from '@/test/helpers/people-test-helpers';

afterEach(() => vi.restoreAllMocks());

function ready() {
  return operation({
    mode: 'plan',
    status: 'ready',
    plan_expires_at: new Date(Date.now() + 3_600_000).toISOString(),
    results: [
      {
        login: 'alice',
        status: 'queued',
        predicted_status: 'invited',
        predicted_code: 'invitation_created',
      },
    ],
  });
}

describe('explicit server plan confirmation', () => {
  it('shows predictions without writing and creates a separate receipt only after confirmation', async () => {
    const plan = ready();
    const execution = operation({ id: receiptId(2), plan_of: plan.id });
    let confirmed = false;
    const api = mockApi({
      'GET /operations/:id': () => ({ data: confirmed ? execution : plan }),
      'POST /operations/:id/execute': () => {
        confirmed = true;
        return { data: execution };
      },
    });
    const onUrlUpdate = vi.fn();
    const { user } = renderPeople({ search: `?receipt=${plan.id}`, onUrlUpdate });
    expect(
      await screen.findByRole('heading', { name: /Predicted: Invitation sent/ })
    ).toBeInTheDocument();
    expect(api.to('POST', '/operations/:id/execute')).toHaveLength(0);
    await user.click(screen.getByRole('button', { name: /Apply changes/ }));
    await waitFor(() => expect(api.to('POST', '/operations/:id/execute')).toHaveLength(1));
    expect(api.to('POST', '/operations/:id/execute')[0].data).toBeUndefined();
    await waitFor(() =>
      expect(onUrlUpdate.mock.calls.at(-1)?.[0].searchParams.get('receipt')).toBe(execution.id)
    );
  });

  it('never retries an uncertain confirmation and explicit resend preserves its key', async () => {
    const plan = ready();
    let attempts = 0;
    const api = mockApi({
      'GET /operations/:id': () => ({ data: plan }),
      'POST /operations/:id/execute': () => {
        attempts += 1;
        throw new ApiError({ message: 'Network Error' });
      },
    });
    const { user } = renderPeople({ search: `?receipt=${plan.id}` });
    await user.click(await screen.findByRole('button', { name: /Apply changes/ }));
    await screen.findByText(/The response is uncertain/);
    expect(attempts).toBe(1);
    expect(screen.queryByRole('button', { name: /Apply changes/ })).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Send the same request again' }));
    await waitFor(() => expect(attempts).toBe(2));
    const [first, second] = api.to('POST', '/operations/:id/execute');
    expect(second.headers['Idempotency-Key']).toBe(first.headers['Idempotency-Key']);
  });

  it('offers a fresh plan instead of executing an expired one', async () => {
    let current = { ...ready(), plan_expires_at: '2020-01-01T00:00:00Z' };
    const api = mockApi({
      'GET /operations/:id': () => ({ data: current }),
      'POST /operations': () => {
        current = { ...current, id: receiptId(2), status: 'planning' };
        return { data: current };
      },
    });
    const { user } = renderPeople({ search: `?receipt=${current.id}` });
    await user.click(await screen.findByRole('button', { name: 'Create a new preview' }));
    await waitFor(() => expect(api.to('POST', '/operations')).toHaveLength(1));
    expect(api.to('POST', '/operations')[0].data).toMatchObject({ mode: 'plan', kind: 'invite' });
    expect(api.to('POST', '/operations/:id/execute')).toHaveLength(0);
  });

  it('requires destructive acknowledgment again before execution and offers cancellation', async () => {
    const plan = { ...ready(), kind: 'member_removal' as const };
    const api = mockApi({
      'GET /operations/:id': () => ({ data: plan }),
      'POST /operations/:id/cancel': () => ({
        data: { ...plan, status: 'interrupted', cancel_requested_at: new Date().toISOString() },
      }),
    });
    const { user } = renderPeople({ search: `?receipt=${plan.id}` });
    const confirm = await screen.findByRole('button', { name: /Apply changes/ });
    expect(confirm).toBeDisabled();
    await user.click(
      screen.getByRole('checkbox', { name: /I understand this removes, cancels, or deletes/ })
    );
    expect(confirm).toBeEnabled();
    await user.click(screen.getByRole('button', { name: 'Cancel preview' }));
    await waitFor(() => expect(api.to('POST', '/operations/:id/cancel')).toHaveLength(1));
    expect(api.to('POST', '/operations/:id/execute')).toHaveLength(0);
  });
});

describe('plan action failures', () => {
  it('shows safe copy for a rejected execution and keeps confirmation unlocked for a new key', async () => {
    const plan = ready();
    const api = mockApi({
      'GET /operations/:id': () => ({ data: plan }),
      'POST /operations/:id/execute': () => {
        throw new ApiError({
          message: 'upstream secret detail',
          status: 403,
          code: 'forbidden',
        });
      },
    });
    const { user } = renderPeople({ search: `?receipt=${plan.id}` });
    await user.click(await screen.findByRole('button', { name: /Apply changes/ }));
    expect(await screen.findByText(/Your access to acme changed/)).toBeInTheDocument();
    expect(screen.queryByText(/upstream secret detail/)).not.toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: 'Send the same request again' })
    ).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: /Apply changes/ }));
    await waitFor(() => expect(api.to('POST', '/operations/:id/execute')).toHaveLength(2));
    const [first, second] = api.to('POST', '/operations/:id/execute');
    expect(second.headers['Idempotency-Key']).not.toBe(first.headers['Idempotency-Key']);
  });

  it('reports a rejected cancellation without raw upstream text', async () => {
    const plan = ready();
    mockApi({
      'GET /operations/:id': () => ({ data: plan }),
      'POST /operations/:id/cancel': () => {
        throw new ApiError({ message: 'upstream secret detail', status: 409, code: 'conflict' });
      },
    });
    const { user } = renderPeople({ search: `?receipt=${plan.id}` });
    await user.click(await screen.findByRole('button', { name: 'Cancel preview' }));
    expect(
      await screen.findByText(
        'Cancellation was rejected. Check current progress before another action.'
      )
    ).toBeInTheDocument();
    expect(screen.queryByText(/upstream secret detail/)).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Send the cancel again' })).not.toBeInTheDocument();
  });

  it('keeps uncertain cancellation resendable without claiming the plan was not executed', async () => {
    const plan = ready();
    mockApi({
      'GET /operations/:id': () => ({ data: plan }),
      'POST /operations/:id/cancel': () => {
        throw new ApiError({ message: 'upstream secret detail', status: 502 });
      },
    });
    const { user } = renderPeople({ search: `?receipt=${plan.id}` });
    await user.click(await screen.findByRole('button', { name: 'Cancel preview' }));
    expect(
      await screen.findByText('Cancellation was not confirmed. Check progress before trying again.')
    ).toBeInTheDocument();
    expect(screen.queryByText(/upstream secret detail/)).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Send the cancel again' })).toBeInTheDocument();
  });
});
