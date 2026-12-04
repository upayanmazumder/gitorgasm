import type { Dispatch } from 'react';

import { Button } from '@/components/ui';

import type { Capability } from '../data';
import { blockedReason, type Draft, type DraftError, type WorkspaceAction } from '../draft';
import { ActionField } from './action-field';
import { DraftErrors } from './draft-errors';
import { InvitationDirectory } from './invitation-directory';
import { RoleField } from './role-field';
import { SelectedPeople } from './selected-people';
import { SourceField } from './source-field';
import { TeamField } from './team-field';
import { TeamPayloadFields } from './team-payload-fields';

interface Props {
  login: string;
  capability: Capability;
  draft: Draft;
  errors: readonly DraftError[];
  dispatch: Dispatch<WorkspaceAction>;
  onReview: () => void;
  focus: (target: string) => void;
  register: (target: string) => (element: HTMLElement | null) => void;
}

export function RequestEditor({
  login,
  capability,
  draft,
  errors,
  dispatch,
  onReview,
  focus,
  register,
}: Props) {
  const { actor, max_batch_size: max } = capability;
  const setPeople = (people: Draft['people']) => dispatch({ type: 'setPeople', people });
  const blocked = draft.people.filter(person => blockedReason(person, draft.kind, actor) !== null);

  return (
    <div className="space-y-6">
      <ActionField
        kind={draft.kind}
        org={login}
        onChange={kind => dispatch({ type: 'setKind', kind })}
      />
      {['team_membership', 'team_member_removal', 'team_update', 'team_delete'].includes(
        draft.kind
      ) && (
        <TeamField
          login={login}
          team={draft.team}
          onChange={team => dispatch({ type: 'setTeam', team })}
        />
      )}
      {draft.kind === 'organization_role' && (
        <RoleField
          role={draft.role}
          org={login}
          onChange={role => dispatch({ type: 'setRole', role })}
        />
      )}
      {(draft.kind === 'team_create' || draft.kind === 'team_update') && (
        <TeamPayloadFields
          create={draft.kind === 'team_create'}
          payload={draft.payload ?? {}}
          onChange={payload => dispatch({ type: 'setPayload', payload })}
        />
      )}
      {draft.kind === 'invitation_cancellation' && (
        <div className="space-y-3">
          <h4>Pending invitations</h4>
          <InvitationDirectory
            login={login}
            selected={draft.invitation}
            onChange={invitation => dispatch({ type: 'setInvitation', invitation })}
          />
        </div>
      )}
      {[
        'invite',
        'team_membership',
        'organization_role',
        'member_removal',
        'team_member_removal',
      ].includes(draft.kind) && (
        <div className="space-y-8 border-t pt-6">
          <SourceField
            login={login}
            kind={draft.kind}
            actor={actor}
            people={draft.people}
            max={max}
            onChange={setPeople}
          />
          <SelectedPeople
            org={login}
            kind={draft.kind}
            actor={actor}
            people={draft.people}
            max={max}
            onChange={setPeople}
            focus={focus}
            register={register}
          />
        </div>
      )}
      <DraftErrors
        errors={errors}
        blockedCount={blocked.length}
        onRemoveBlocked={() => {
          setPeople(draft.people.filter(person => !blocked.includes(person)));
          focus('selected');
        }}
        register={register}
      />
      <div className="flex justify-end border-t pt-4">
        <Button onClick={onReview}>Review request</Button>
      </div>
    </div>
  );
}
