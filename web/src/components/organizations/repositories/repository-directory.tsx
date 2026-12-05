'use client';

import {
  LoadingRows,
  Pagination,
  SectionCard,
  usePageParams,
  useSearchParam,
} from '@/components/common';

import { ReadError } from '../feedback';
import type { SyncStatus } from '../sync';
import { RepositoryEmpty } from './repository-empty';
import { RepositorySearch } from './repository-search';
import { RepositoryTable } from './repository-table';
import { useRepositories } from './use-repositories';

interface Props {
  login: string;
  status: SyncStatus | undefined;
}

export function RepositoryDirectory({ login, status }: Props) {
  const { page, perPage, setPage, setPerPage } = usePageParams();
  const search = useSearchParam();
  const repositories = useRepositories(
    login,
    { page, per_page: perPage, ...(search.q ? { q: search.q } : {}) },
    status ? status.succeeded_at : undefined
  );
  const data = !repositories.isError ? repositories.data : undefined;
  const updating = search.pending || repositories.isFetching || repositories.isPlaceholderData;

  return (
    <SectionCard title="Repository list" description="Sorted by name.">
      <div className="space-y-6">
        <RepositorySearch
          value={search.text}
          updating={updating && !repositories.isPending}
          onChange={search.setText}
          onClear={search.clear}
        />
        {repositories.isPending && <LoadingRows columns={3} />}
        {repositories.isError && (
          <ReadError
            error={repositories.error}
            subject="repositories"
            org={login}
            retrying={repositories.isFetching}
            onRetry={() => void repositories.refetch()}
          />
        )}
        {data?.data.length ? (
          <RepositoryTable
            repositories={data.data}
            info={data.page}
            onPageChange={setPage}
            onPerPageChange={setPerPage}
          />
        ) : data && data.page.total_pages > 0 ? (
          // A page past the end only needs the pager to correct itself.
          <Pagination info={data.page} onPageChange={setPage} onPerPageChange={setPerPage} />
        ) : (
          data &&
          !repositories.isPlaceholderData && (
            <RepositoryEmpty login={login} searching={search.q.trim().length > 0} status={status} />
          )
        )}
      </div>
    </SectionCard>
  );
}
