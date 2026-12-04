import type { ReactNode } from 'react';
import { ExternalLink } from 'lucide-react';

import { DataTable, SectionCard, type Column } from '@/components/common';
import { formatCount } from '@/utils/number';

import { eventTotal } from '../analytics';
import type { Repository } from './data';

interface Props {
  repositories: Repository[];
  collected: boolean;
  footer?: ReactNode;
}

function githubUrl(fullName: string) {
  return `https://github.com/${fullName.split('/').map(encodeURIComponent).join('/')}`;
}

const columns: Column<Repository>[] = [
  {
    id: 'repository',
    header: 'Repository',
    className: 'max-w-64 wrap-anywhere',
    cell: repository => (
      <a
        href={githubUrl(repository.full_name)}
        aria-label={`Open ${repository.full_name} on GitHub`}
        className="inline-flex items-center gap-1.5 underline-offset-4 hover:underline"
      >
        {repository.full_name}
        <ExternalLink aria-hidden="true" className="size-3.5 text-muted-foreground" />
      </a>
    ),
  },
  {
    id: 'events',
    header: 'Events',
    align: 'end',
    cell: repository => formatCount(eventTotal(repository.counts)),
  },
  {
    id: 'additions',
    header: 'Lines added',
    align: 'end',
    cell: repository => formatCount(repository.additions),
  },
  {
    id: 'deletions',
    header: 'Lines removed',
    align: 'end',
    cell: repository => formatCount(repository.deletions),
  },
];

export function ProfileRepositories({ repositories, collected, footer }: Props) {
  return (
    <SectionCard title="Repositories" footer={footer}>
      <DataTable
        caption="Events and line changes by repository in this period"
        columns={columns}
        rows={repositories}
        getKey={repository => String(repository.repository_id)}
        empty={
          <p className="text-muted-foreground">
            {collected
              ? 'No repository activity in this period.'
              : 'Repository activity shows up after the first sync.'}
          </p>
        }
      />
    </SectionCard>
  );
}
