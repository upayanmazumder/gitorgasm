import { StatusMessage } from '@/components/ui';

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

export function ReviewDetails({ org, request }: Props) {
  const { body, teamName } = request;
  return (
    <div className="space-y-6">
      <p className="font-semibold">{describeRequest(describedFrozen(request), org)}</p>
      <dl className="grid gap-x-6 gap-y-2 md:grid-cols-[max-content_1fr]">
        <dt className="text-sm font-medium text-muted-foreground">Organization</dt>
        <dd className="font-semibold wrap-anywhere">{org}</dd>
        <dt className="text-sm font-medium text-muted-foreground">Action</dt>
        <dd className="font-semibold">{ACTION_LABELS[body.kind]}</dd>
        {teamName && (
          <>
            <dt className="text-sm font-medium text-muted-foreground">Team</dt>
            <dd className="font-semibold wrap-anywhere">{teamName}</dd>
          </>
        )}
        {body.kind === 'organization_role' && (
          <>
            <dt className="text-sm font-medium text-muted-foreground">New role</dt>
            <dd className="font-semibold">{ROLE_LABELS[body.role]}</dd>
          </>
        )}
        {'payload' in body &&
          Object.entries(body.payload).map(([field, value]) => (
            <div key={field} className="contents">
              <dt className="text-sm font-medium text-muted-foreground">Team {field}</dt>
              <dd className="wrap-anywhere whitespace-pre-wrap">
                {value === '' ? '(empty — clears description)' : value}
              </dd>
            </div>
          ))}
      </dl>
      <StatusMessage role="status">
        Creating a server plan makes no GitHub changes. Review its predictions, then explicitly
        confirm execution.
      </StatusMessage>
      {body.kind === 'organization_role' && (
        <p>
          Owner changes grant or remove complete administrative access. Only active members can have
          their role changed.
        </p>
      )}
      {body.kind === 'team_membership' && request.unconfirmed.length > 0 && (
        <p>
          GitHub may invite {request.unconfirmed.join(', ')} to {org} before they can join the team.
          Existing maintainers keep their role.
        </p>
      )}
      <div className="space-y-2">
        <h3 id="people-review-list-heading">Exact targets in this request</h3>
        {body.kind === 'team_create' ? (
          <p>New team: {body.payload.name}. GitHub assigns the slug.</p>
        ) : (
          <ol
            aria-labelledby="people-review-list-heading"
            className="list-decimal gap-8 pl-6 md:columns-2 lg:columns-3"
          >
            {body.targets.map(target => {
              const label =
                target.kind === 'login'
                  ? target.login
                  : target.kind === 'invitation'
                    ? `Invitation ${target.id}`
                    : target.slug;
              return (
                <li key={label} className="break-inside-avoid wrap-anywhere">
                  {label}
                </li>
              );
            })}
          </ol>
        )}
      </div>
    </div>
  );
}
