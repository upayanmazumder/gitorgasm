import { describe, expect, it } from 'vitest';

import { operation } from '@/test/helpers/people-test-helpers';

import { operationSchema, operationsPageSchema } from '../schemas';
import type { Kind } from '../types';

const kinds: Kind[] = [
  'invite',
  'team_membership',
  'organization_role',
  'member_removal',
  'team_member_removal',
  'invitation_cancellation',
  'team_create',
  'team_update',
  'team_delete',
];

describe('v2 receipt boundaries', () => {
  it.each(kinds)('reads %s receipts and their history summaries', kind => {
    const data = operation({ kind });
    expect(operationSchema.safeParse({ data }).success).toBe(true);
    expect(
      operationsPageSchema.safeParse({
        data: [data],
        page: { page: 1, per_page: 25, total_items: 1, total_pages: 1 },
      }).success
    ).toBe(true);
  });

  it.each(['planning', 'ready'] as const)('reads %s plans without claiming a write', status => {
    const data = operation({
      mode: 'plan',
      status,
      payload: { name: 'Platform team', description: '', privacy: 'closed' },
      results: [
        {
          target_kind: 'team',
          target_ref: 'Platform team',
          login: null,
          status: 'queued',
          predicted_status: 'succeeded',
          predicted_code: 'team_created',
        },
      ],
    });
    expect(operationSchema.parse({ data }).data).toEqual(data);
  });

  it('retains nullable resource identities and stable returned identities', () => {
    const data = operation({
      kind: 'team_create',
      results: [
        {
          target_kind: 'team',
          target_ref: 'Platform team',
          login: null,
          status: 'succeeded',
          result_id: 42,
          result_slug: 'platform-team',
        },
      ],
    });
    expect(operationSchema.parse({ data }).data.results).toEqual(data.results);
  });

  it.each(['mode', 'plan_of', 'plan_expires_at', 'cancel_requested_at', 'payload'])(
    'rejects a receipt missing required %s',
    field => {
      const data = { ...operation(), [field]: undefined };
      expect(operationSchema.safeParse({ data }).success).toBe(false);
    }
  );

  it.each([
    'target_kind',
    'target_ref',
    'login',
    'predicted_status',
    'predicted_code',
    'result_id',
    'result_slug',
  ])('rejects a target missing required %s', field => {
    const data = operation();
    const results = [{ ...data.results[0], [field]: undefined }];
    expect(operationSchema.safeParse({ data: { ...data, results } }).success).toBe(false);
  });

  it.each([{ payload: null }, { payload: [] }, { payload: 'payload' }])(
    'rejects a non-object payload $payload',
    ({ payload }) => {
      expect(operationSchema.safeParse({ data: { ...operation(), payload } }).success).toBe(false);
    }
  );
});
