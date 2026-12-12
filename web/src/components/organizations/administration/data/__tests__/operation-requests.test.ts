import { describe, expect, it } from 'vitest';

import { operationRequestSchema } from '../request-schema';
import type { OperationRequest } from '../types';

const login = { kind: 'login' as const, login: 'alice' };
const requests: OperationRequest[] = [
  { kind: 'invite', mode: 'plan', targets: [login] },
  { kind: 'team_membership', mode: 'plan', targets: [login], team_slug: 'platform' },
  { kind: 'organization_role', mode: 'plan', targets: [login], role: 'admin' },
  { kind: 'member_removal', mode: 'plan', targets: [login] },
  { kind: 'team_member_removal', mode: 'plan', targets: [login], team_slug: 'platform' },
  { kind: 'invitation_cancellation', mode: 'plan', targets: [{ kind: 'invitation', id: 80 }] },
  {
    kind: 'team_create',
    mode: 'plan',
    targets: [],
    payload: { name: 'Platform', privacy: 'closed' },
  },
  {
    kind: 'team_update',
    mode: 'plan',
    targets: [{ kind: 'team', slug: 'platform' }],
    payload: { description: '' },
  },
  { kind: 'team_delete', mode: 'plan', targets: [{ kind: 'team', slug: 'platform' }] },
];

describe('strict typed operation inputs', () => {
  it.each(requests)('accepts $kind for both plan and execution', body => {
    expect(operationRequestSchema.parse(body)).toEqual(body);
    expect(operationRequestSchema.parse({ ...body, mode: 'execute' })).toEqual({
      ...body,
      mode: 'execute',
    });
  });

  it.each([
    { kind: 'invite', mode: 'plan', targets: [{ kind: 'login', login: 'alice', id: 1 }] },
    { kind: 'member_removal', mode: 'plan', targets: [login], role: 'member' },
    { kind: 'invitation_cancellation', mode: 'plan', targets: [{ kind: 'login', login: 'alice' }] },
    {
      kind: 'team_create',
      mode: 'plan',
      targets: [{ kind: 'team', slug: 'guessed' }],
      payload: { name: 'Name', privacy: 'secret' },
    },
    {
      kind: 'team_update',
      mode: 'plan',
      targets: [{ kind: 'team', slug: 'platform' }],
      payload: {},
    },
    {
      kind: 'team_update',
      mode: 'plan',
      targets: [{ kind: 'team', slug: 'platform' }],
      payload: { parent_team_id: 1 },
    },
    {
      kind: 'team_delete',
      mode: 'plan',
      targets: [{ kind: 'team', slug: 'platform' }],
      payload: {},
    },
  ])('rejects cross-kind or unknown fields', body => {
    expect(operationRequestSchema.safeParse(body).success).toBe(false);
  });

  it('keeps an intentional empty description distinct from an unchanged description', () => {
    const base = {
      kind: 'team_update',
      mode: 'plan',
      targets: [{ kind: 'team', slug: 'platform' }],
    };
    expect(
      operationRequestSchema.parse({ ...base, payload: { privacy: 'closed' } })
    ).not.toHaveProperty('payload.description');
    expect(operationRequestSchema.parse({ ...base, payload: { description: '' } })).toHaveProperty(
      'payload.description',
      ''
    );
  });
});
