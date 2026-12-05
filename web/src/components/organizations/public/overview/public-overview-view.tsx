'use client';

import { PageBody, PageHeader, PageSkeleton, Timestamp } from '@/components/common';
import { LinkButton } from '@/components/ui';
import { githubOrganizationUrl } from '@/lib/github';

import { isPublicDataMissing, usePublicOrganization, usePublicOverview } from '../data';
import { PublicReadError } from '../feedback/public-read-error';
import { PublicDataNotice } from '../notice/public-data-notice';
import { ReportState } from '../report/report-state';
import { RequestReportButton } from '../report/request-report-button';
import { PublicOverviewActivity } from './public-overview-activity';
import { PublicOverviewStats } from './public-overview-stats';

export function PublicOverviewView({ login }: { login: string }) {
  const organization = usePublicOrganization(login);
  const overview = usePublicOverview(login);
  const data = overview.data;
  const missing = isPublicDataMissing(overview.error);
  const error = overview.isError && !missing ? overview.error : organization.error;
  const asOf = data?.data_as_of ?? organization.data?.data_as_of;

  return (
    <PageBody>
      <PageHeader
        title={login}
        description="Public GitHub activity"
        actions={
          <>
            <LinkButton external variant="outline" href={githubOrganizationUrl(login)}>
              View on GitHub
            </LinkButton>
            {organization.data?.source === 'report' && (
              <RequestReportButton login={login} variant="outline">
                Refresh report
              </RequestReportButton>
            )}
          </>
        }
        meta={
          asOf && (
            <span>
              Data up to <Timestamp value={asOf} />
            </span>
          )
        }
      />
      {data && <PublicDataNotice login={login} source={data.source} />}
      {error && (
        <PublicReadError
          error={error}
          retrying={overview.isFetching || organization.isFetching}
          onRetry={() => {
            void overview.refetch();
            void organization.refetch();
          }}
        />
      )}
      {!error && (overview.isPending || (missing && organization.isPending)) && <PageSkeleton />}
      {!error && missing && organization.data && (
        <ReportState login={login} organization={organization.data} />
      )}
      {data && (
        <>
          <PublicOverviewStats overview={data} />
          <PublicOverviewActivity overview={data} />
        </>
      )}
    </PageBody>
  );
}
