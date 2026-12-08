'use client';

import { isOrganizationMissing } from '@/api';
import { PageBody, PageHeader, PageSkeleton, PeriodSelect, usePeriod } from '@/components/common';

import { PeriodLabel, useOverview, usePeriodFallback } from '../analytics';
import { isReadDenied, ReadError } from '../feedback';
import { SyncPanel, usePublicationRefetch, useSyncStatus } from '../sync';
import { OverviewActivity } from './overview-activity';
import { OverviewEmpty } from './overview-empty';
import { OverviewStats } from './overview-stats';

interface Props {
  login: string;
}

export function OverviewView({ login }: Props) {
  const [period] = usePeriod();
  const overview = useOverview(login, period);
  const sync = useSyncStatus(login);
  // A failed status read must not trigger refetches from stale scoring state.
  const status = sync.isError ? undefined : sync.data;
  usePublicationRefetch(status, overview.refetch);
  const data = overview.data && !isReadDenied(overview.error) ? overview.data : undefined;
  usePeriodFallback(data);

  return (
    <PageBody>
      <PageHeader
        title={login}
        description={
          isOrganizationMissing(overview.error) ? undefined : 'Your organization at a glance.'
        }
        actions={<PeriodSelect />}
        meta={data && <PeriodLabel from={data.from} to={data.to} />}
      />
      {overview.isPending && <PageSkeleton />}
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
            <SyncPanel login={login} query={sync} size="full" />
            <OverviewEmpty login={login} />
          </>
        ) : (
          <>
            <OverviewStats login={login} overview={data} />
            <OverviewActivity login={login} overview={data} period={period} />
            <SyncPanel login={login} query={sync} size="full" />
          </>
        ))}
    </PageBody>
  );
}
