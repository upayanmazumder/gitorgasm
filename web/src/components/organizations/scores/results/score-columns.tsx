import Link from 'next/link';

import { UserAvatar, type Column } from '@/components/common';
import { Badge } from '@/components/ui';
import { routes } from '@/lib/routes';
import { formatCount } from '@/utils/number';

import type { ContributorScore, RepositoryScore, ScoreView, TeamScore } from '../data';

export type ScoreRow = ContributorScore | RepositoryScore | TeamScore;

const NAME_HEADER: Record<ScoreView, string> = {
  contributors: 'Contributor',
  repositories: 'Repository',
  teams: 'Team',
};

export function rowName(row: ScoreRow): string {
  if ('userId' in row) return row.userLogin || `User ${row.userId}`;
  return 'repoName' in row ? row.repoName : row.teamName || row.teamSlug;
}

function Name({ login, row }: { login: string; row: ScoreRow }) {
  if ('userId' in row) {
    return (
      <span className="flex items-center gap-2">
        <UserAvatar login={rowName(row)} size="sm" />
        <Link
          className="underline underline-offset-4"
          href={routes.org(login).contributor(row.userId)}
        >
          {rowName(row)}
        </Link>
      </span>
    );
  }
  if ('repoName' in row) return <span className="wrap-anywhere">{row.repoName}</span>;
  return (
    <span>
      {rowName(row)}
      <span className="block text-sm text-muted-foreground">{row.memberCount} members</span>
    </span>
  );
}

function Rank({ rank }: { rank: number }) {
  if (rank > 3) return <span className="tabular">{rank}</span>;
  return (
    <Badge className="bg-sidebar-primary text-sidebar-primary-foreground tabular">{rank}</Badge>
  );
}

function Score({ score, max }: { score: number; max: number }) {
  const width = max > 0 ? Math.max(0, (score / max) * 100) : 0;
  return (
    <span className="inline-flex items-center gap-2">
      {Number(score.toFixed(2))}
      <span aria-hidden="true" className="h-1.5 w-16 overflow-hidden rounded-full bg-chart-track">
        <span className="block h-full rounded-full bg-chart-1" style={{ width: `${width}%` }} />
      </span>
    </span>
  );
}

const count = (id: string, header: string, pick: (row: ScoreRow) => number): Column<ScoreRow> => ({
  id,
  header,
  align: 'end',
  cell: row => formatCount(pick(row)),
});

export function scoreColumns(login: string, view: ScoreView, max: number): Column<ScoreRow>[] {
  return [
    { id: 'rank', header: 'Rank', cell: row => <Rank rank={row.rank} /> },
    { id: 'name', header: NAME_HEADER[view], cell: row => <Name login={login} row={row} /> },
    {
      id: 'score',
      header: 'Score',
      align: 'end',
      cell: row => <Score score={row.score} max={max} />,
    },
    count('commits', 'Commits', row => row.counts.commits),
    count('prs', 'PRs', row => row.counts.pullRequests),
    count('reviews', 'Reviews', row => row.counts.reviews),
    count('issues', 'Issues', row => row.counts.issues),
    {
      id: 'lines',
      header: 'Lines +/−',
      align: 'end',
      cell: row => (
        <span className="whitespace-nowrap">
          <span className="text-success">+{formatCount(row.additions)}</span>{' '}
          <span className="text-destructive">−{formatCount(row.deletions)}</span>
        </span>
      ),
    },
  ];
}
