'use client';

import { Button, panelVariants, StatusMessage } from '@/components/ui';

import { ReadError } from '../feedback';
import { SyncDetails } from './sync-details';
import { useSyncNow } from './use-sync-now';
import { syncStatusPending, type SyncStatusQuery } from './use-sync-status';

interface Props {
  login: string;
  query: SyncStatusQuery;
}

export function SyncPanel({ login, query }: Props) {
  const sync = useSyncNow(login);
  const status = query.data;
  const pending = status?.state === 'queued' || status?.state === 'running';
  return (
    <section className={panelVariants({ className: 'space-y-6 p-6' })}>
      <div className="flex flex-wrap items-center justify-between gap-4">
        <h2>Sync and scoring status</h2>
        <Button
          disabled={sync.isPending || pending || !status || query.isError}
          onClick={() => sync.mutate()}
        >
          {sync.isPending ? 'Requesting sync…' : pending ? 'Sync pending' : 'Sync now'}
        </Button>
      </div>
      <p className="text-sm text-muted-foreground">
        Metadata, the People directory, and contribution scores update independently. Pending work
        refreshes every 3 seconds only while this page is visible.
      </p>
      {query.isPending && <StatusMessage role="status">Loading sync status…</StatusMessage>}
      {query.isError && (
        <ReadError
          error={query.error}
          subject="sync status"
          org={login}
          retrying={query.isFetching}
          onRetry={() => void query.refetch()}
        />
      )}
      {status && !query.isError && <SyncDetails status={status} />}
      {sync.isError && (
        <ReadError
          error={sync.error}
          subject="sync status"
          org={login}
          retrying={sync.isPending}
          onRetry={() => sync.mutate()}
        />
      )}
      {sync.isSuccess && (
        <StatusMessage role="status" tone="success">
          {sync.data.duplicate ? 'A pending sync already exists.' : 'Sync queued.'} Job{' '}
          {sync.data.job_id}.
        </StatusMessage>
      )}
      {status && !syncStatusPending(status) && !query.isError && (
        <Button variant="outline" disabled={query.isFetching} onClick={() => void query.refetch()}>
          Check status again
        </Button>
      )}
    </section>
  );
}
