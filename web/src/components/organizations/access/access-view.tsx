'use client';

import { PageHeader, PageShell } from '@/components/layout';
import { Button, LinkButton, panelVariants, StatusMessage } from '@/components/ui';

import { AccessActions } from '../account/access-actions';
import { ReadError } from '../feedback';
import { OrganizationNav } from '../navigation';
import { AccessCapabilities } from './access-capabilities';
import { AccessRequirements } from './access-requirements';
import { useInstallationAccess } from './use-installation-access';

interface Props {
  login: string;
}

export function AccessView({ login }: Props) {
  const query = useInstallationAccess(login);
  const access = !query.isError ? query.data : undefined;
  return (
    <PageShell width="wide">
      <div className="space-y-6">
        <PageHeader
          lead={
            <LinkButton href="/organizations" variant="link">
              Organizations
            </LinkButton>
          }
          title={`${login} access`}
          description="Inspect live GitHub App permissions, subscriptions, and your organization capabilities."
        />
        <OrganizationNav login={login} current="access" />
      </div>
      {query.isPending && <StatusMessage role="status">Checking live GitHub access…</StatusMessage>}
      {query.isError && (
        <ReadError
          error={query.error}
          subject="organization access"
          org={login}
          retrying={query.isFetching}
          onRetry={() => void query.refetch()}
        />
      )}
      {access && (
        <>
          <section className={panelVariants({ className: 'space-y-4 p-6' })}>
            <h2>Installation</h2>
            <dl className="grid gap-4 md:grid-cols-2">
              <div>
                <dt className="font-medium">Installation ID</dt>
                <dd>{access.installation_id}</dd>
              </div>
              <div>
                <dt className="font-medium">Suspension</dt>
                <dd>{access.suspended ? 'Suspended' : 'Not suspended'}</dd>
              </div>
              <div>
                <dt className="font-medium">Repository selection</dt>
                <dd>
                  {access.repository_selection === 'all'
                    ? 'All repositories'
                    : 'Selected repositories only'}
                </dd>
              </div>
              <div>
                <dt className="font-medium">Checked at (UTC)</dt>
                <dd>
                  <time dateTime={access.checked_at}>
                    {new Date(access.checked_at).toISOString()}
                  </time>
                </dd>
              </div>
            </dl>
            <Button
              variant="outline"
              disabled={query.isFetching}
              onClick={() => void query.refetch()}
            >
              {query.isFetching ? 'Checking access…' : 'Check access again'}
            </Button>
          </section>
          <AccessCapabilities login={login} access={access} />
          <AccessRequirements access={access} />
        </>
      )}
      <section className="space-y-4">
        <h2>Connect or refresh access</h2>
        <AccessActions />
      </section>
    </PageShell>
  );
}
