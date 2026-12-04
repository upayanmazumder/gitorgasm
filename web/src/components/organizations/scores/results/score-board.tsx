import { DataTable, EmptyState } from '@/components/common';

import type { ScoreView } from '../data';
import { rowName, scoreColumns, type ScoreRow } from './score-columns';
import { ScoreDetails } from './score-details';

const CAPTION: Record<ScoreView, string> = {
  contributors: 'Contributor scores',
  repositories: 'Repository scores',
  teams: 'Team scores',
};

interface Props {
  login: string;
  view: ScoreView;
  rows: ScoreRow[];
}

const rowKey = (row: ScoreRow) =>
  'userId' in row ? String(row.userId) : 'repoName' in row ? row.repoName : row.teamSlug;

export function ScoreBoard({ login, view, rows }: Props) {
  const max = Math.max(0, ...rows.map(row => row.score));
  return (
    <DataTable
      caption={CAPTION[view]}
      columns={scoreColumns(login, view, max)}
      rows={rows}
      getKey={rowKey}
      rowLabel={rowName}
      rowExpansion={row => <ScoreDetails row={row} />}
      empty={
        <EmptyState
          pose="search"
          headingLevel={3}
          title="No scores for these filters"
          description="Try a longer period or fewer filters."
        />
      }
    />
  );
}
