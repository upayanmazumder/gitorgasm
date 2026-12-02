import { RadioField } from '@/components/ui';

import { ACTION_LABELS, type Draft } from '../draft';

const KINDS = Object.keys(ACTION_LABELS) as Draft['kind'][];

function helpText(kind: Draft['kind'], org: string) {
  switch (kind) {
    case 'invite':
      return `GitHub sends each person an invitation to join ${org} as a member.`;
    case 'team_membership':
      return `People join the team as team members. GitHub invites people who are not members of ${org} yet.`;
    case 'organization_role':
      return 'Set the organization role of current members.';
    case 'member_removal':
      return `Remove current members from ${org}.`;
    case 'team_member_removal':
      return 'Remove memberships from the selected team.';
    case 'invitation_cancellation':
      return 'Cancel one pending invitation by its stable invitation ID.';
    case 'team_create':
      return 'Create a team with an explicit name and privacy.';
    case 'team_update':
      return 'Update only the fields you explicitly select. Other fields remain unchanged.';
    case 'team_delete':
      return 'Delete the selected team and its memberships.';
  }
}

interface Props {
  kind: Draft['kind'];
  org: string;
  onChange: (kind: Draft['kind']) => void;
}

export function ActionField({ kind, org, onChange }: Props) {
  return (
    <fieldset aria-describedby="people-action-help" className="min-w-0 space-y-2">
      <legend className="mb-2 text-sm font-medium">Action</legend>
      <div className="grid gap-2 md:flex md:flex-wrap md:gap-x-6">
        {KINDS.map(option => (
          <RadioField
            key={option}
            name="people-action"
            value={option}
            label={ACTION_LABELS[option]}
            checked={kind === option}
            onChange={() => onChange(option)}
          />
        ))}
      </div>
      <p id="people-action-help" className="max-w-[60ch] text-sm text-muted-foreground">
        {helpText(kind, org)}
      </p>
    </fieldset>
  );
}
