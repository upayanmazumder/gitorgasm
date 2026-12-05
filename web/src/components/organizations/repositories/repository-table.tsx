import type { ComponentProps } from 'react';
import { ExternalLink } from 'lucide-react';

import { DataTable, Pagination, Timestamp, type Column, type PerPage } from '@/components/common';

import type { Repository } from './schemas';

function githubUrl(fullName: string) {
  return `https://github.com/${fullName.split('/').map(encodeURIComponent).join('/')}`;
}

const COLUMNS: Column<Repository>[] = [
  {
    id: 'repository',
    header: 'Repository',
    className: 'min-w-64 whitespace-normal',
    cell: repository => (
      <div className="space-y-1">
        <a
          href={githubUrl(repository.full_name)}
          aria-label={`Open ${repository.full_name} on GitHub`}
          className="inline-flex items-center gap-1.5 font-medium break-all underline-offset-4 hover:underline"
        >
          {repository.full_name}
          <ExternalLink aria-hidden="true" className="size-3.5 shrink-0 text-muted-foreground" />
        </a>
        {repository.description && (
          <p className="line-clamp-2 text-muted-foreground">{repository.description}</p>
        )}
      </div>
    ),
  },
  {
    id: 'pushed',
    header: 'Last push',
    cell: repository => <Timestamp value={repository.pushed_at} fallback="Not reported" />,
  },
  {
    id: 'synced',
    header: 'Synced',
    cell: repository => <Timestamp value={repository.synced_at} />,
  },
];

interface Props {
  repositories: Repository[];
  info: ComponentProps<typeof Pagination>['info'];
  onPageChange: (page: number) => void;
  onPerPageChange: (perPage: PerPage) => void;
}

export function RepositoryTable({ repositories, info, onPageChange, onPerPageChange }: Props) {
  return (
    <div className="space-y-4">
      <DataTable
        caption="Repositories, sorted by name"
        columns={COLUMNS}
        rows={repositories}
        getKey={repository => String(repository.github_id)}
      />
      <Pagination info={info} onPageChange={onPageChange} onPerPageChange={onPerPageChange} />
    </div>
  );
}
