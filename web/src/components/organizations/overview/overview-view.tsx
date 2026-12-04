'use client';

import { LoadingCards, PageBody, PageHeader } from '@/components/common';
import { Skeleton } from '@/components/ui';

import { PeriodLabel, useOverview } from '../analytics';
import { isReadDenied, ReadError } from '../feedback';
import { SyncPanel, usePublicationRefetch, useSyncStatus } from '../sync';
import { OverviewActivity } from './overview-activity';
import { OverviewEmpty } from './overview-empty';
import { OverviewStats } from './overview-stats';

interface Props {
  login: string;
}

export function OverviewView({ login }: Props) {
  const overview = useOverview(login);
  const sync = useSyncStatus(login);
  // A failed status read must not trigger refetches from stale scoring state.
  const status = sync.isError ? undefined : sync.data;
  usePublicationRefetch(status, overview.refetch);
  const data = overview.data && !isReadDenied(overview.error) ? overview.data : undefined;

  return (
    <PageBody>
      <PageHeader
        title={login}
        description="Your organization at a glance."
        meta={data && <PeriodLabel from={data.from} to={data.to} />}
      />
      {overview.isPending && (
        <>
          <LoadingCards />
          <Skeleton className="h-64" />
        </>
      )}
      {overview.isError && (
        <ReadError
          error={overview.error}
          subject="activity"
          org={login}
          retrying={overview.isFetching}
          onRetry={() => void overview.refetch()}
        />
      )}
      {data &&
        (data.from === null ? (
          <>
            <OverviewEmpty login={login} />
            <SyncPanel login={login} query={sync} size="full" />
          </>
        ) : (
          <>
            <OverviewStats login={login} overview={data} />
            <OverviewActivity login={login} overview={data} />
            <SyncPanel login={login} query={sync} size="full" />
          </>
        ))}
    </PageBody>
  );
}
