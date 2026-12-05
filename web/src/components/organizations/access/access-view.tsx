'use client';

import { isOrganizationMissing } from '@/api';
import { LoadingRows, PageBody, PageHeader, SectionCard, Timestamp } from '@/components/common';

import { ReadError } from '../feedback';
import { AccessCapabilities } from './access-capabilities';
import { AccessEvents } from './access-events';
import { AccessInstallation } from './access-installation';
import { AccessLinks } from './access-links';
import { AccessRequirements } from './access-requirements';
import { useInstallationAccess } from './use-installation-access';

export function AccessView({ login }: { login: string }) {
  const query = useInstallationAccess(login);
  const access = !query.isError ? query.data : undefined;
  const refetch = () => void query.refetch();
  const missing = isOrganizationMissing(query.error);
  return (
    <PageBody>
      <PageHeader
        title="Access"
        description={
          missing ? undefined : 'What the Gitorgasm app can see and do in this organization.'
        }
        actions={<AccessLinks />}
        meta={
          access && (
            <span>
              Checked <Timestamp value={access.checked_at} />
            </span>
          )
        }
      />
      {query.isPending && (
        <SectionCard title="Installation">
          <LoadingRows rows={4} columns={3} />
        </SectionCard>
      )}
      {query.isError && (
        <ReadError
          error={query.error}
          subject="organization access"
          org={login}
          retrying={query.isFetching}
          onRetry={refetch}
        />
      )}
      {access && (
        <>
          <AccessInstallation access={access} checking={query.isFetching} onCheck={refetch} />
          <AccessCapabilities login={login} access={access} />
          <AccessRequirements access={access} />
          <AccessEvents access={access} />
        </>
      )}
    </PageBody>
  );
}
