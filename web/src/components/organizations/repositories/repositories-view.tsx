'use client';

import { PageBody, PageHeader } from '@/components/common';

import { useSyncStatus } from '../sync';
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
      <RepositoryDirectory
        key={login}
        login={login}
        status={sync.isError ? undefined : sync.data}
      />
    </PageBody>
  );
}
