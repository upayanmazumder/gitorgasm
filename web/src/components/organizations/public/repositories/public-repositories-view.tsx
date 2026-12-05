'use client';

import { PageBody, PageHeader, PageSkeleton } from '@/components/common';

import { usePublicOrganization, type PublicOrganization } from '../data';
import { PublicReadError } from '../feedback/public-read-error';
import { PublicDataNotice } from '../notice/public-data-notice';
import { ReportState } from '../report/report-state';
import { PublicRepositoryList } from './public-repository-list';

// A report that has not finished once has nothing to list yet.
function listableSource(organization: PublicOrganization): 'installation' | 'report' | null {
  if (organization.source === 'installation') return 'installation';
  return organization.source === 'report' && organization.data_as_of !== null ? 'report' : null;
}

export function PublicRepositoriesView({ login }: { login: string }) {
  const query = usePublicOrganization(login);
  const organization = query.data;
  const source = organization ? listableSource(organization) : null;

  return (
    <PageBody>
      <PageHeader title="Repositories" description="Public repositories of this organization." />
      {query.isPending && <PageSkeleton />}
      {query.isError && (
        <PublicReadError
          error={query.error}
          retrying={query.isFetching}
          onRetry={() => void query.refetch()}
        />
      )}
      {organization && !source && <ReportState login={login} organization={organization} />}
      {source && (
        <>
          <PublicDataNotice login={login} source={source} />
          <PublicRepositoryList login={login} />
        </>
      )}
    </PageBody>
  );
}
