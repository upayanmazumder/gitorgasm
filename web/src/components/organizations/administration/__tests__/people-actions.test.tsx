import { screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { ACTION_LABELS } from '../draft';
import { choose, mockApi, operation, paste, renderPeople, review } from './people-test-helpers';

afterEach(() => vi.restoreAllMocks());

const newKinds = [
  'member_removal',
  'team_member_removal',
  'invitation_cancellation',
  'team_create',
  'team_update',
  'team_delete',
] as const;

describe('typed new administration actions', () => {
  it.each(newKinds)('locally reviews %s and submits only a no-write plan', async kind => {
    const resource = kind === 'team_create' || kind === 'team_update' || kind === 'team_delete';
    const invitation = kind === 'invitation_cancellation';
    const plan = operation({
      kind,
      mode: 'plan',
      status: 'planning',
      target_count: 1,
      team_slug: kind === 'team_member_removal' ? 'platform' : null,
      payload:
        kind === 'team_create'
          ? { name: 'New team', privacy: 'secret' }
          : kind === 'team_update'
            ? { description: '' }
            : {},
      results: [
        {
          target_kind: resource ? 'team' : invitation ? 'invitation' : 'login',
          target_ref: resource
            ? kind === 'team_create'
              ? 'New team'
              : 'platform'
            : invitation
              ? '80'
              : 'alice',
          login: resource || invitation ? null : 'alice',
          status: 'queued',
        },
      ],
    });
    const api = mockApi({
      'GET /invitations': () => ({
        data: [
          {
            id: 80,
            invitee_id: null,
            invitee_login: null,
            role: 'direct_member',
            invited_at: '2026-01-01T00:00:00Z',
            team_count: 0,
          },
        ],
        next_cursor: null,
      }),
      'POST /operations': () => ({ data: plan }),
      'GET /operations/:id': () => ({ data: plan }),
    });
    const { user } = renderPeople();
    await choose(user, ACTION_LABELS[kind]);
    if (kind === 'member_removal' || kind === 'team_member_removal') await paste(user, 'alice');
    if (kind === 'team_member_removal' || kind === 'team_update' || kind === 'team_delete') {
      await user.selectOptions(await screen.findByRole('combobox', { name: 'Team' }), 'Platform');
    }
    if (kind === 'team_create') {
      await user.type(screen.getByRole('textbox', { name: 'Team name' }), 'New team');
      await user.selectOptions(screen.getByRole('combobox', { name: 'Team privacy' }), 'Secret');
    }
    if (kind === 'team_update')
      await user.click(
        screen.getByRole('checkbox', { name: 'Change description (empty clears it)' })
      );
    if (kind === 'invitation_cancellation')
      await user.click(
        await screen.findByRole('radio', { name: 'Unresolved invitee · invitation 80' })
      );
    await review(user);
    expect(api.to('POST', '/operations')).toHaveLength(0);
    if (
      ['member_removal', 'team_member_removal', 'invitation_cancellation', 'team_delete'].includes(
        kind
      )
    ) {
      await user.click(screen.getByRole('checkbox', { name: /I understand this removes access/ }));
    }
    await user.click(screen.getByRole('button', { name: 'Create server plan' }));
    await waitFor(() => expect(api.to('POST', '/operations')).toHaveLength(1));
    expect(api.to('POST', '/operations')[0].data).toMatchObject({ kind, mode: 'plan' });
    if (kind === 'team_update')
      expect(api.to('POST', '/operations')[0].data).toMatchObject({ payload: { description: '' } });
    if (kind === 'invitation_cancellation')
      expect(api.to('POST', '/operations')[0].data).toMatchObject({
        targets: [{ kind: 'invitation', id: 80 }],
      });
    expect(api.to('POST', '/operations/:id/execute')).toHaveLength(0);
  });
});
