'use client';

import { PageHeader, PageShell } from '@/components/layout';
import { LinkButton, StatusMessage } from '@/components/ui';

import { isReadDenied, ReadError } from '../feedback';
import { OrganizationNav } from '../navigation';
import { useOverview } from './data';
import { DataStatus } from './display';
import { OverviewSummary } from './overview-summary';
import { TopContributors } from './top-contributors';

interface Props {
  login: string;
}

export function AnalyticsView({ login }: Props) {
  const overview = useOverview(login);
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
          <DataStatus state={overview.data.state} />
          <OverviewSummary overview={overview.data} />
          <TopContributors login={login} overview={overview.data} />
        </>
      )}
    </PageShell>
  );
}
