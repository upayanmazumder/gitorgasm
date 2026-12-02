import { operationRequestSchema } from '../data/request-schema';
import { blockedReason } from './people';
import type { Actor, Draft, DraftError, Frozen } from './types';

export function draftBody(draft: Draft) {
  const { kind } = draft;
  const mode = 'plan' as const;
  const targets = draft.people.map(person => ({ kind: 'login' as const, login: person.login }));
  switch (kind) {
    case 'invite':
    case 'member_removal':
      return { kind, mode, targets };
    case 'team_membership':
    case 'team_member_removal':
      return { kind, mode, targets, team_slug: draft.team?.slug };
    case 'organization_role':
      return { kind, mode, targets, role: draft.role };
    case 'invitation_cancellation':
      return { kind, mode, targets: [{ kind: 'invitation', id: draft.invitation?.id }] };
    case 'team_create':
      return { kind, mode, targets: [], payload: draft.payload ?? {} };
    case 'team_update':
      return {
        kind,
        mode,
        targets: [{ kind: 'team', slug: draft.team?.slug }],
        payload: draft.payload ?? {},
      };
    case 'team_delete':
      return { kind, mode, targets: [{ kind: 'team', slug: draft.team?.slug }] };
  }
}

export function validateDraft(draft: Draft, actor: Actor): DraftError[] {
  const errors: DraftError[] = [];
  const loginAction =
    !draft.kind.startsWith('team_') ||
    draft.kind === 'team_membership' ||
    draft.kind === 'team_member_removal';
  if (loginAction && draft.kind !== 'invitation_cancellation' && draft.people.length === 0)
    errors.push('no_people');
  if (
    ['team_membership', 'team_member_removal', 'team_update', 'team_delete'].includes(draft.kind) &&
    !draft.team
  )
    errors.push('no_team');
  if (draft.kind === 'organization_role' && !draft.role) errors.push('no_role');
  if (draft.kind === 'invitation_cancellation' && !draft.invitation) errors.push('no_invitation');
  if (loginAction && draft.people.some(person => blockedReason(person, draft.kind, actor) !== null))
    errors.push('blocked_people');
  if (errors.length === 0 && !operationRequestSchema.safeParse(draftBody(draft)).success)
    errors.push('invalid_fields');
  return errors;
}

export function buildRequest(draft: Draft): Frozen {
  return {
    body: operationRequestSchema.parse(draftBody(draft)),
    teamName: draft.team?.name ?? draft.payload?.name ?? null,
    unconfirmed: draft.people.filter(person => !person.member).map(person => person.login),
  };
}
