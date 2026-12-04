'use client';

import { LoadingCards, PageBody, PageHeader, SectionCard } from '@/components/common';
import { Skeleton } from '@/components/ui';

import { isReadDenied, ReadError } from '../feedback';
import { processingProgress, usePublicationRefetch, useSyncStatus } from '../sync';
import { ActivityChart } from './activity-chart';
import { AnalyticsStats } from './analytics-stats';
import { useOverview } from './data';
import { DataStatus, PeriodLabel } from './display';
import { TopContributors } from './top-contributors';

interface Props {
  login: string;
}

export function AnalyticsView({ login }: Props) {
  const overview = useOverview(login);
  const sync = useSyncStatus(login);
  usePublicationRefetch(sync.isError ? undefined : sync.data, overview.refetch);
  // A failed status read must not leave stale queue state on screen.
  const processing = processingProgress(sync.isError ? undefined : sync.data);
  const data = isReadDenied(overview.error) ? undefined : overview.data;

  return (
    <PageBody>
      <PageHeader
        title="Analytics"
        description="Activity across your organization."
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
      {data && (
        <>
          {sync.isError && (
            <ReadError
              error={sync.error}
              subject="sync status"
              org={login}
              retrying={sync.isFetching}
              onRetry={() => void sync.refetch()}
            />
          )}
          <DataStatus login={login} state={data.state} processing={processing} />
          <AnalyticsStats overview={data} />
          <div className="grid gap-6 lg:grid-cols-3">
            <SectionCard
              title="Activity"
              description="Events by type in this period. Bots are included."
              className="lg:col-span-2"
            >
              <ActivityChart counts={data.counts} />
            </SectionCard>
            <TopContributors login={login} overview={data} />
          </div>
        </>
      )}
    </PageBody>
  );
}
