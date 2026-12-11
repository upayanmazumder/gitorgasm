import { KeyValueList, Notice } from '@/components/common';

import {
  ACTION_LABELS,
  describedFrozen,
  describeRequest,
  ROLE_LABELS,
  type Frozen,
} from '../draft';

interface Props {
  org: string;
  request: Frozen;
}

function targetLabel(target: Frozen['body']['targets'][number]) {
  if (target.kind === 'login') return target.login;
  if (target.kind === 'invitation') return `Invitation ${target.id}`;
  return target.slug;
}

export function ReviewDetails({ org, request }: Props) {
  const { body, teamName } = request;
  const items = [
    { label: 'Organization', value: org },
    { label: 'Action', value: ACTION_LABELS[body.kind] },
    ...(teamName ? [{ label: 'Team', value: teamName }] : []),
    ...(body.kind === 'organization_role'
      ? [{ label: 'New role', value: ROLE_LABELS[body.role] }]
      : []),
    ...('payload' in body
      ? Object.entries(body.payload).map(([field, value]) => ({
          label: `Team ${field}`,
          value: (
            <span className="whitespace-pre-wrap">
              {value === '' ? '(empty — clears the description)' : value}
            </span>
          ),
        }))
      : []),
  ];

  return (
    <div className="space-y-6">
      <p className="font-semibold">{describeRequest(describedFrozen(request), org)}</p>
      <KeyValueList items={items} columns={2} />
      <Notice tone="info">Creating a preview changes nothing on GitHub.</Notice>
      {body.kind === 'organization_role' && (
        <>
          <p>Owners have full admin access. Only active members can have their role changed.</p>
          <p>
            If someone leaves {org} while this request runs, GitHub may invite them back instead of
            changing their role. GitHub has no way to prevent this. The request then stops, and
            people after them are not tried. Check their membership on GitHub before you retry.
          </p>
        </>
      )}
      {body.kind === 'team_membership' && request.unconfirmed.length > 0 && (
        <p>
          GitHub may invite {request.unconfirmed.join(', ')} to {org} before they can join the team.
          Existing maintainers keep their role.
        </p>
      )}
      <div className="space-y-2">
        <h4 id="people-review-list-heading">Exact targets in this request</h4>
        {body.kind === 'team_create' ? (
          <p>New team: {body.payload.name}. GitHub assigns the slug.</p>
        ) : (
          <ol
            aria-labelledby="people-review-list-heading"
            className="list-decimal gap-8 pl-6 md:columns-2"
          >
            {body.targets.map(target => (
              <li key={targetLabel(target)} className="break-inside-avoid wrap-anywhere">
                {targetLabel(target)}
              </li>
            ))}
          </ol>
        )}
      </div>
    </div>
  );
}
