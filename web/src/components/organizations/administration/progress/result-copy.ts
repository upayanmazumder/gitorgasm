import type { Kind, Operation, ResultStatus, TargetResult } from '../data';

// Display order: what needs attention first, then what succeeded.
const GROUP_ORDER: readonly ResultStatus[] = [
  'running',
  'unknown',
  'failed',
  'not_attempted',
  'invited',
  'succeeded',
  'unchanged',
  'queued',
];

const SUMMARY_ORDER: readonly ResultStatus[] = [
  'succeeded',
  'invited',
  'unchanged',
  'failed',
  'unknown',
  'not_attempted',
];

const LABELS: Record<ResultStatus, string> = {
  succeeded: 'Changed',
  invited: 'Invitation sent',
  unchanged: 'Unchanged',
  failed: 'Failed',
  unknown: 'Outcome unknown',
  not_attempted: 'Not attempted',
  running: 'In progress',
  queued: 'Waiting',
};

const SUCCEEDED_LABELS: Record<Kind, string> = {
  invite: 'Invitation sent',
  team_membership: 'Added to team',
  organization_role: 'Role changed',
  member_removal: 'Removed from organization',
  team_member_removal: 'Removed from team',
  invitation_cancellation: 'Invitation cancelled',
  team_create: 'Team created',
  team_update: 'Team updated',
  team_delete: 'Team deleted',
};

const UNCHANGED_LABELS: Partial<Record<Kind, string>> = {
  invite: 'Already a member or invited',
  team_membership: 'Already on the team or invited',
  organization_role: 'Already has this role',
};

const SUMMARY_TERMS: Partial<Record<ResultStatus, string>> = {
  succeeded: 'changed',
  invited: 'invited',
  unchanged: 'unchanged',
  failed: 'failed',
  unknown: 'unknown',
  not_attempted: 'not attempted',
};

// An invitation can report succeeded or invited. Both mean the same to the user.
function groupOf(kind: Kind, status: ResultStatus): ResultStatus {
  return kind === 'invite' && status === 'succeeded' ? 'invited' : status;
}

export interface ResultGroup {
  status: ResultStatus;
  label: string;
  results: TargetResult[];
}

export function groupResults({
  kind,
  results,
  mode,
}: Pick<Operation, 'kind' | 'results' | 'mode'>): ResultGroup[] {
  return GROUP_ORDER.map(status => ({
    status,
    label: `${mode === 'plan' ? 'Predicted: ' : ''}${
      status === 'succeeded'
        ? SUCCEEDED_LABELS[kind]
        : status === 'unchanged'
          ? (UNCHANGED_LABELS[kind] ?? LABELS[status])
          : status === 'invited' && kind === 'team_membership'
            ? 'Invited to organization and team'
            : LABELS[status]
    }`,
    results: results.filter(
      result =>
        groupOf(
          kind,
          mode === 'plan' ? (result.predicted_status ?? result.status) : result.status
        ) === status
    ),
  })).filter(group => group.results.length > 0);
}

export function countStatus(operation: Operation, status: ResultStatus) {
  return operation.results.filter(result => groupOf(operation.kind, result.status) === status)
    .length;
}

export function summarize(operation: Operation) {
  return SUMMARY_ORDER.map(status => ({ status, count: countStatus(operation, status) }))
    .filter(term => term.count > 0)
    .map(term => `${term.count} ${SUMMARY_TERMS[term.status]}`)
    .join(', ');
}

export function hasProblems(operation: Operation) {
  return (
    countStatus(operation, 'failed') +
      countStatus(operation, 'unknown') +
      countStatus(operation, 'not_attempted') >
    0
  );
}

export function countDone(operation: Operation) {
  return operation.results.filter(
    result => result.status !== 'queued' && result.status !== 'running'
  ).length;
}
