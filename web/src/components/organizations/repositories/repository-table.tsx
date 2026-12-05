import type { ComponentProps } from 'react';

import {
  DataTable,
  ExternalLink,
  Pagination,
  Timestamp,
  type Column,
  type PerPage,
  type TableSort,
} from '@/components/common';
import type { OrgMode } from '@/components/shell/org-mode';
import { githubRepositoryUrl } from '@/lib/github';
import { formatCount } from '@/utils/number';

// The fields private and public repository rows share.
interface RepositoryRow {
  github_id: number;
  full_name: string;
  description: string | null;
  language: string | null;
  stargazers: number;
  pushed_at: string | null;
  synced_at?: string;
}

const COLUMNS: Column<RepositoryRow>[] = [
  {
    id: 'repository',
    header: 'Repository',
    sortKey: 'name',
    className: 'min-w-64 whitespace-normal',
    cell: repository => (
      <div className="space-y-1">
        <ExternalLink
          href={githubRepositoryUrl(repository.full_name)}
          aria-label={`Open ${repository.full_name} on GitHub`}
          className="font-medium break-all"
        >
          {repository.full_name}
        </ExternalLink>
        {repository.description && (
          <p className="line-clamp-2 text-muted-foreground">{repository.description}</p>
        )}
      </div>
    ),
  },
  {
    id: 'language',
    header: 'Language',
    cell: repository => repository.language ?? '—',
  },
  {
    id: 'stars',
    header: 'Stars',
    align: 'end',
    sortKey: 'stars',
    sortFirst: 'desc',
    cell: repository => formatCount(repository.stargazers),
  },
  {
    id: 'pushed',
    header: 'Last push',
    sortKey: 'pushed',
    sortFirst: 'desc',
    cell: repository => <Timestamp value={repository.pushed_at} fallback="Not reported" />,
  },
];

const SYNCED: Column<RepositoryRow> = {
  id: 'synced',
  header: 'Synced',
  cell: repository => <Timestamp value={repository.synced_at} />,
};

interface Props {
  repositories: RepositoryRow[];
  mode: OrgMode;
  sort: TableSort;
  info: ComponentProps<typeof Pagination>['info'];
  onPageChange: (page: number) => void;
  onPerPageChange: (perPage: PerPage) => void;
}

export function RepositoryTable({
  repositories,
  mode,
  sort,
  info,
  onPageChange,
  onPerPageChange,
}: Props) {
  return (
    <div className="space-y-4">
      <DataTable
        caption="Repositories"
        columns={mode === 'public' ? COLUMNS : [...COLUMNS, SYNCED]}
        rows={repositories}
        getKey={repository => String(repository.github_id)}
        sort={sort}
      />
      <Pagination info={info} onPageChange={onPageChange} onPerPageChange={onPerPageChange} />
    </div>
  );
}
