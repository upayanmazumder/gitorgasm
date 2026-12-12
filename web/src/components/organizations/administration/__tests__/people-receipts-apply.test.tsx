import { focusManager } from '@tanstack/react-query';
import { screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { ApiError } from '@/api';
import {
  confirmInvite,
  mockApi,
  operation,
  peoplePage,
  receiptId,
  renderPeople,
} from '@/test/helpers/people-test-helpers';

import type { Operation } from '../data';

afterEach(() => {
  vi.restoreAllMocks();
  vi.useRealTimers();
  focusManager.setFocused(undefined);
});

describe('enqueue outcomes', () => {
  it('keeps the review after a definitive rejection and uses a new key on the next confirm', async () => {
    const api = mockApi({
      'POST /operations': () => {
        throw new ApiError({ message: 'raw upstream text', status: 400, code: 'invalid_request' });
      },
    });
    const { user } = renderPeople();
    await confirmInvite(user);

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Gitorgasm did not accept this request.'
    );
    expect(screen.queryByText(/raw upstream text/)).not.toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Review request' })).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: 'Create preview' }));
    await waitFor(() => expect(api.to('POST', '/operations')).toHaveLength(2));

    const [first, second] = api.to('POST', '/operations');
    expect(second.headers['Idempotency-Key']).not.toBe(first.headers['Idempotency-Key']);
  });

  it('asks for GitHub sign-in again when the authorization expired during the request', async () => {
    mockApi({
      'POST /operations': () => {
        throw new ApiError({
          message: 'raw',
          status: 401,
          code: 'github_reauthentication_required',
        });
      },
    });
    const { user } = renderPeople();
    await confirmInvite(user);

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Your GitHub authorization expired. Gitorgasm did not send this request.'
    );
    await user.click(screen.getByRole('button', { name: 'Sign in again' }));
    expect(
      within(await screen.findByRole('dialog')).getByRole('link', { name: 'Sign in with GitHub' })
    ).toHaveAttribute('href', expect.stringMatching(/^\/api\/v1\/auth\/login\?return_to=/));
  });
});

describe('receipt progress', () => {
  beforeEach(() => vi.useFakeTimers({ shouldAdvanceTime: true }));

  it('never calls an interrupted receipt a success and retries only what was not attempted', async () => {
    const interrupted: Operation = operation({
      kind: 'team_membership',
      team_slug: 'platform',
      status: 'interrupted',
      completed_at: '2026-11-03T10:01:00Z',
      target_count: 4,
      results: [
        { login: 'alice', status: 'succeeded', code: null, message: null },
        { login: 'bob', status: 'unknown', code: 'membership_changed', message: 'Check GitHub.' },
        { login: 'carol', status: 'not_attempted', code: 'interrupted', message: null },
        { login: 'dave', status: 'not_attempted', code: 'interrupted', message: null },
      ],
    });
    const api = mockApi({
      'GET /members': () => ({
        data: [{ id: 11, login: 'zoe', role: 'member' }],
        ...peoplePage(1),
      }),
      'GET /operations/:id': () => ({ data: interrupted }),
    });
    const { user } = renderPeople({
      search: `?receipt=${receiptId(1)}`,
      advanceTimers: vi.advanceTimersByTime,
    });

    expect(await screen.findByText(/Stopped before it finished/)).toHaveTextContent(
      '1 changed, 1 not confirmed, 2 not tried'
    );
    const github = screen.getByRole('link', {
      name: /^Open acme people on GitHub\s*\(opens in a new tab\)$/,
    });
    expect(github).toHaveAttribute('href', 'https://github.com/orgs/acme/people');
    expect(github).toHaveAttribute('target', '_blank');
    expect(github).toHaveAttribute('rel', 'noopener noreferrer');

    const again = screen.getByRole('button', { name: 'Review again for 2 people' });
    expect(again).toBeEnabled();
    await user.click(again);

    const list = await screen.findByRole('list', { name: 'Selected people' });
    expect(
      within(list)
        .getAllByRole('listitem')
        .map(item => item.textContent)
    ).toEqual([expect.stringMatching(/^carol/), expect.stringMatching(/^dave/)]);
    expect(screen.getByRole('radio', { name: 'Add to a team' })).toBeChecked();
    expect(await screen.findByRole('combobox', { name: 'Team' })).toHaveTextContent(/platform/i);
    expect(api.to('POST', '/operations')).toHaveLength(0);
  });
});
