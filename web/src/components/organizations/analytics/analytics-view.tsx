'use client';

import { PageHeader, PageShell } from '@/components/layout';
import { LinkButton, StatusMessage } from '@/components/ui';

import { isReadDenied, ReadError } from '../feedback';
import { OrganizationNav } from '../navigation';
import { processingProgress, usePublicationRefetch, useSyncStatus } from '../sync';
import { useOverview } from './data';
import { DataStatus } from './display';
import { OverviewSummary } from './overview-summary';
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
  return (
    <PageShell width="wide" className="min-w-0 wrap-anywhere">
      <div className="min-w-0 space-y-6">
        <PageHeader
          lead={
            <LinkButton href="/organizations" variant="link">
              Organizations
            </LinkButton>
          }
          title={`${login} analytics`}
        />
        <OrganizationNav login={login} current="analytics" />
      </div>
      {overview.isPending && <StatusMessage role="status">Loading analytics…</StatusMessage>}
      {overview.isError && (
        <ReadError
          error={overview.error}
          subject="activity"
          org={login}
          retrying={overview.isFetching}
          onRetry={() => void overview.refetch()}
        />
      )}
      {overview.data && !isReadDenied(overview.error) && (
        <>
          {sync.isError && (
            <ReadError
              error={sync.error}
              subject="processing status"
              org={login}
              retrying={sync.isFetching}
              onRetry={() => void sync.refetch()}
            />
          )}
          <DataStatus login={login} state={overview.data.state} processing={processing} />
          <OverviewSummary overview={overview.data} />
          <TopContributors login={login} overview={overview.data} />
        </>
      )}
    </PageShell>
  );
}
