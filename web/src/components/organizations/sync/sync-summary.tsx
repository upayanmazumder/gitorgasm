import { KeyValueList, StatusBadge, Timestamp } from '@/components/common';

import type { SyncStatus } from './schemas';
import { repositoryBadge } from './sync-copy';
import { peopleSyncPending } from './use-sync-status';

function PeopleValue({ people }: { people: SyncStatus['people'] }) {
  const pending = peopleSyncPending(people);
  return (
    <span className="flex flex-wrap items-center gap-2">
      <Timestamp value={people.last_succeeded_at} />
      {pending && <StatusBadge tone="working">Syncing</StatusBadge>}
      {!pending && people.last_error_code && <StatusBadge tone="error">Failed</StatusBadge>}
    </span>
  );
}

export function SyncSummary({ status, columns = 1 }: { status: SyncStatus; columns?: 1 | 2 }) {
  const badge = repositoryBadge(status.state);
  return (
    <KeyValueList
      columns={columns}
      items={[
        {
          label: 'Repositories',
          value: (
            <span className="flex flex-wrap items-center gap-2">
              <Timestamp value={status.succeeded_at} />
              <StatusBadge tone={badge.tone}>{badge.label}</StatusBadge>
            </span>
          ),
        },
        { label: 'People', value: <PeopleValue people={status.people} /> },
        {
          label: 'Scores',
          value: <Timestamp value={status.scoring.last_scored_at} fallback="Not ready yet" />,
        },
        {
          label: 'Data up to',
          value: <Timestamp value={status.scoring.data_as_of} fallback="Nothing ready yet" />,
        },
      ]}
    />
  );
}
