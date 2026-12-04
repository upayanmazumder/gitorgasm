import { Timestamp, UserAvatar } from '@/components/common';
import { RadioGroupItem } from '@/components/ui';

import type { Invitation } from '../data/schemas';

interface Props {
  invitation: Invitation;
  idPrefix: string;
  selectable: boolean;
}

export function InvitationRow({ invitation, idPrefix, selectable }: Props) {
  const labelId = `${idPrefix}-${invitation.id}-label`;
  const detailId = `${idPrefix}-${invitation.id}-detail`;
  const Row = selectable ? 'label' : 'li';
  return (
    <Row className="flex items-center gap-3 px-4 py-3">
      {selectable && (
        <RadioGroupItem
          value={String(invitation.id)}
          aria-labelledby={labelId}
          aria-describedby={detailId}
        />
      )}
      <UserAvatar login={invitation.invitee_login ?? '?'} size="sm" />
      <span className="min-w-0 space-y-0.5">
        <span id={labelId} className="block font-medium wrap-anywhere">
          {invitation.invitee_login ?? 'Unresolved invitee'} · invitation {invitation.id}
        </span>
        <span id={detailId} className="block text-sm text-muted-foreground">
          {invitation.role.replace(/_/g, ' ')} · Invited <Timestamp value={invitation.invited_at} />{' '}
          · {invitation.team_count} {invitation.team_count === 1 ? 'team' : 'teams'}
        </span>
      </span>
    </Row>
  );
}
