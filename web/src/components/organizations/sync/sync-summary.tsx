import { KeyValueList, StatusLabel, Timestamp } from '@/components/common';

import type { SyncStatus } from './schemas';
import { repositoryBadge } from './sync-copy';
import { peopleSyncPending } from './use-sync-status';

function PeopleValue({ people }: { people: SyncStatus['people'] }) {
  const pending = peopleSyncPending(people);
  return (
    <span className="flex flex-wrap items-center gap-2">
      <Timestamp value={people.last_succeeded_at} />
      {pending && <StatusLabel tone="working">Syncing</StatusLabel>}
      {!pending && people.last_error_code && <StatusLabel tone="error">Failed</StatusLabel>}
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
              <StatusLabel tone={badge.tone}>{badge.label}</StatusLabel>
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
