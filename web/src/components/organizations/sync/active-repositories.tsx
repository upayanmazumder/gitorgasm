import { useId } from 'react';

import { DataTable, Timestamp, type Column } from '@/components/common';
import { Badge } from '@/components/ui';
import { formatCount } from '@/utils/number';

import type { ActiveRepository } from './schemas';

const phaseLabel: Record<ActiveRepository['phase'], string> = {
  commits: 'Commits',
  pulls: 'Pull requests',
  issues: 'Issues',
  comments: 'Comments',
  review_comments: 'Review comments',
};

const columns: Column<ActiveRepository>[] = [
  {
    id: 'repository',
    header: 'Repository',
    cell: item => <span className="font-medium wrap-anywhere">{item.repository}</span>,
  },
  {
    id: 'phase',
    header: 'Collecting',
    cell: item => <Badge variant="outline">{phaseLabel[item.phase]}</Badge>,
  },
  {
    id: 'events',
    header: 'Events found',
    align: 'end',
    cell: item => <span className="tabular">{formatCount(item.events_collected)}</span>,
  },
  {
    id: 'checkpoint',
    header: 'Last checkpoint',
    cell: item => <Timestamp value={item.checkpoint_at} fallback="Not recorded" />,
  },
];

interface Props {
  repositories: ActiveRepository[];
}

// Outside the live region: each checkpoint changes these counts and must not re-announce.
export function ActiveRepositories({ repositories }: Props) {
  const headingId = useId();
  if (repositories.length === 0) return null;
  return (
    <div role="group" aria-labelledby={headingId} className="min-w-0 space-y-2">
      <p id={headingId} className="font-medium">
        Repositories being collected now
      </p>
      <p className="text-sm text-muted-foreground">
        Events found so far. They show up in scores after processing.
      </p>
      <DataTable
        caption="Repositories being collected now"
        columns={columns}
        rows={repositories}
        getKey={item => item.repository}
      />
    </div>
  );
}
