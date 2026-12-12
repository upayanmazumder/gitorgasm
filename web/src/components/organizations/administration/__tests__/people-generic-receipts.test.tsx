import { act, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import {
  mockApi,
  operation,
  pageOf,
  receiptId,
  renderPeople,
} from '@/test/helpers/people-test-helpers';

import type { Operation, TargetResult } from '../data';

interface ReceiptCase {
  kind: Operation['kind'];
  targetKind: TargetResult['target_kind'];
  ref: string;
  login: string | null;
}

const cases: ReceiptCase[] = [
  { kind: 'member_removal', targetKind: 'login', ref: 'alice', login: 'Alice' },
  { kind: 'invitation_cancellation', targetKind: 'invitation', ref: '42', login: null },
  { kind: 'team_create', targetKind: 'team', ref: 'Platform team', login: null },
];

afterEach(() => {
  vi.restoreAllMocks();
  vi.useRealTimers();
});

describe('generic receipt reads', () => {
  it.each(cases)(
    'renders $kind in history and progress without a login-only fallback',
    async entry => {
      const data = operation({
        kind: entry.kind,
        status: 'completed',
        team_slug: null,
        target_count: 1,
        completed_at: '2026-11-03T10:01:00Z',
        results: [
          {
            target_kind: entry.targetKind,
            target_ref: entry.ref,
            login: entry.login,
            status: 'succeeded',
            result_id: 42,
            result_slug: entry.targetKind === 'team' ? 'platform' : null,
          },
        ],
      });
      mockApi({
        'GET /operations': () => ({ data: [data], ...pageOf(1) }),
        'GET /operations/:id': () => ({ data }),
      });
      renderPeople({ search: `?receipt=${receiptId(1)}` });

      expect(await screen.findByText(entry.login ?? entry.ref)).toBeInTheDocument();
      expect(screen.queryByRole('button', { name: /Review again/ })).not.toBeInTheDocument();
    }
  );

  it('never reloads a generic interrupted request into the people editor', async () => {
    const data = operation({
      kind: 'team_delete',
      status: 'interrupted',
      target_count: 1,
      results: [
        {
          target_kind: 'team',
          target_ref: 'platform',
          login: null,
          status: 'not_attempted',
        },
      ],
    });
    mockApi({ 'GET /operations/:id': () => ({ data }) });
    renderPeople({ search: `?receipt=${receiptId(1)}` });

    expect(await screen.findByText('platform')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Review again/ })).not.toBeInTheDocument();
  });

  it('polls planning receipts until ready and then stops polling', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    let reads = 0;
    const planning = operation({
      kind: 'team_create',
      mode: 'plan',
      status: 'planning',
      target_count: 1,
      payload: { name: 'Platform team', privacy: 'closed' },
      results: [
        { target_kind: 'team', target_ref: 'Platform team', login: null, status: 'queued' },
      ],
    });
    const ready = {
      ...planning,
      status: 'ready' as const,
      completed_at: '2026-11-03T10:01:00Z',
      plan_expires_at: '2026-11-03T11:01:00Z',
      results: planning.results.map(result => ({
        ...result,
        predicted_status: 'succeeded' as const,
        predicted_code: 'team_created',
      })),
    };
    const api = mockApi({
      'GET /operations': () => ({ data: [reads > 1 ? ready : planning], ...pageOf(1) }),
      'GET /operations/:id': () => ({ data: ++reads === 1 ? planning : ready }),
    });
    renderPeople({
      search: `?receipt=${receiptId(1)}`,
      advanceTimers: vi.advanceTimersByTime,
    });
    expect((await screen.findAllByText('Platform team')).length).toBeGreaterThan(0);

    await act(() => vi.advanceTimersByTimeAsync(3_000));

    expect(api.to('GET', '/operations/:id')).toHaveLength(2);
    await act(() => vi.advanceTimersByTimeAsync(15_000));
    expect(api.to('GET', '/operations/:id')).toHaveLength(2);
  });
});
