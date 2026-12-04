'use client';

import { PageBody, PageHeader } from '@/components/common';

import { SyncPanel, useSyncStatus } from '../sync';
import { RepositoryDirectory } from './repository-directory';

interface Props {
  login: string;
}

export function RepositoriesView({ login }: Props) {
  const sync = useSyncStatus(login);
  return (
    <PageBody>
      <PageHeader
        title="Repositories"
        description="Repositories Gitorgasm tracks in this organization."
      />
      <SyncPanel login={login} query={sync} size="full" />
      <RepositoryDirectory
        key={login}
        login={login}
        status={sync.isError ? undefined : sync.data}
      />
    </PageBody>
  );
}
