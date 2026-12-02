'use client';

import { PageHeader, PageShell } from '@/components/layout';
import { LinkButton } from '@/components/ui';

import { OrganizationNav } from '../navigation';
import { SyncPanel, useSyncStatus } from '../sync';
import { RepositoryDirectory } from './repository-directory';

interface Props {
  login: string;
}

export function RepositoriesView({ login }: Props) {
  const sync = useSyncStatus(login);
  return (
    <PageShell width="wide">
      <div className="space-y-6">
        <PageHeader
          lead={
            <LinkButton href="/organizations" variant="link">
              Organizations
            </LinkButton>
          }
          title={`${login} repositories`}
          description="Browse synced repository metadata and inspect independent directory, ingestion, and scoring progress."
        />
        <OrganizationNav login={login} current="repositories" />
      </div>
      <SyncPanel login={login} query={sync} />
      <RepositoryDirectory
        key={login}
        login={login}
        status={sync.isError ? undefined : sync.data}
      />
    </PageShell>
  );
}
