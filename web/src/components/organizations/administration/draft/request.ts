import type { Kind, Role } from '../data';
import type { Frozen } from './types';

export { buildRequest, validateDraft } from './operation-input';

export const ACTION_LABELS: Record<Kind, string> = {
  invite: 'Invite to the organization',
  team_membership: 'Add to a team',
  organization_role: 'Change organization role',
  member_removal: 'Remove from the organization',
  team_member_removal: 'Remove from a team',
  invitation_cancellation: 'Cancel an invitation',
  team_create: 'Create a team',
  team_update: 'Update a team',
  team_delete: 'Delete a team',
};

export const ROLE_LABELS: Record<Role, string> = { member: 'Member', admin: 'Organization owner' };

export function people(count: number) {
  return count === 1 ? '1 person' : `${count} people`;
}

export type Acknowledgment = 'owner' | 'outsiders' | 'destructive';

// Access-changing actions are acknowledged at local review and again at server-plan confirmation.
export function requiredAcknowledgment({ body, unconfirmed }: Frozen): Acknowledgment | null {
  if (body.kind === 'organization_role' && body.role === 'admin') return 'owner';
  if (
    ['member_removal', 'team_member_removal', 'invitation_cancellation', 'team_delete'].includes(
      body.kind
    )
  )
    return 'destructive';
  if (body.kind === 'organization_role') return 'owner';
  if (body.kind === 'team_membership' && unconfirmed.length > 0) return 'outsiders';
  return null;
}

// The shape that both a reviewed request and a stored receipt can describe.
export interface Described {
  kind: Kind;
  count: number;
  role: Role | null;
  teamName: string | null;
}

export function describedFrozen({ body, teamName }: Frozen): Described {
  return {
    kind: body.kind,
    count: body.kind === 'team_create' ? 1 : body.targets.length,
    role: body.kind === 'organization_role' ? body.role : null,
    teamName,
  };
}

export function describeRequest({ kind, count, role, teamName }: Described, org: string) {
  if (kind === 'invite') return `Invite ${people(count)} to ${org} as members.`;
  if (kind === 'team_membership') return `Add ${people(count)} to the ${teamName} team in ${org}.`;
  if (kind === 'member_removal') return `Remove ${people(count)} from ${org}.`;
  if (kind === 'team_member_removal')
    return `Remove ${people(count)} from the ${teamName} team in ${org}.`;
  if (kind === 'invitation_cancellation') return `Cancel an invitation to ${org}.`;
  if (kind === 'team_create') return `Create a team in ${org}.`;
  if (kind === 'team_update') return `Update the ${teamName} team in ${org}.`;
  if (kind === 'team_delete') return `Delete the ${teamName} team in ${org}.`;
  if (role === 'admin') {
    return count === 1
      ? `Make 1 person an owner of ${org}.`
      : `Make ${count} people owners of ${org}.`;
  }
  return `Set the role of ${people(count)} in ${org} to Member.`;
}

export function confirmLabel({ kind, count, role, teamName }: Described) {
  if (kind === 'invite') return count === 1 ? 'Send 1 invitation' : `Send ${count} invitations`;
  if (kind === 'team_membership') return `Add ${people(count)} to ${teamName}`;
  if (kind === 'member_removal') return `Remove ${people(count)} from the organization`;
  if (kind === 'team_member_removal') return `Remove ${people(count)} from ${teamName}`;
  if (kind === 'invitation_cancellation') return 'Cancel invitation';
  if (kind === 'team_create') return 'Create team';
  if (kind === 'team_update') return 'Update team';
  if (kind === 'team_delete') return 'Delete team';
  if (role === 'admin')
    return count === 1 ? 'Make 1 person an owner' : `Make ${count} people owners`;
  return `Set ${people(count)} to Member`;
}
