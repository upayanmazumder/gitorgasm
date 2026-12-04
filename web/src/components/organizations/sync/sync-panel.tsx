'use client';

import { LoadingRows, Notice, SectionCard } from '@/components/common';
import { Button } from '@/components/ui';

import { ReadError } from '../feedback';
import { SyncActivity } from './sync-activity';
import { SyncCompactProgress } from './sync-compact-progress';
import { SyncNowButton } from './sync-now-button';
import { SyncSummary } from './sync-summary';
import { useSyncNow } from './use-sync-now';
import { syncStatusPending, type SyncStatusQuery } from './use-sync-status';

interface Props {
  login: string;
  query: SyncStatusQuery;
  size?: 'full' | 'compact';
}

export function SyncPanel({ login, query, size = 'full' }: Props) {
  const sync = useSyncNow(login);
  const status = query.isError ? undefined : query.data;
  const compact = size === 'compact';
  const running = status?.state === 'queued' || status?.state === 'running';

  const syncNow = (
    <SyncNowButton
      compact={compact}
      requesting={sync.isPending}
      running={running}
      disabled={!status}
      onClick={() => sync.mutate()}
    />
  );

  const body = (
    <div className="space-y-4">
      {query.isPending && <LoadingRows rows={4} columns={2} />}
      {query.isError && (
        <ReadError
          error={query.error}
          subject="sync status"
          org={login}
          retrying={query.isFetching}
          onRetry={() => void query.refetch()}
        />
      )}
      {status && compact && <SyncCompactProgress status={status} />}
      {status && <SyncSummary status={status} columns={compact ? 1 : 2} />}
      {status && !compact && <SyncActivity status={status} />}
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
        <Notice tone="success">
          {sync.data.duplicate ? 'A sync is already queued.' : 'Sync queued.'}
        </Notice>
      )}
    </div>
  );

  if (compact) {
    return (
      <div className="space-y-4">
        {body}
        {syncNow}
      </div>
    );
  }

  return (
    <SectionCard
      title="Data sync"
      description="Repositories, people, and scores update on their own. This refreshes while the page is open."
      actions={syncNow}
      footer={
        status && (
          <div className="flex w-full flex-wrap items-center justify-between gap-2">
            <p className="text-sm text-muted-foreground tabular">
              Data version {status.scoring.input_version}
            </p>
            {!syncStatusPending(status) && (
              <Button
                variant="ghost"
                size="sm"
                disabled={query.isFetching}
                onClick={() => void query.refetch()}
              >
                Check again
              </Button>
            )}
          </div>
        )
      }
    >
      {body}
    </SectionCard>
  );
}
