import type { ReactNode } from 'react';

import { DataTable } from '@/components/common';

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
  topScore: number;
  empty: ReactNode;
}

const rowKey = (row: ScoreRow) =>
  'userId' in row ? String(row.userId) : 'repoName' in row ? row.repoName : row.teamSlug;

export function ScoreBoard({ login, view, rows, topScore, empty }: Props) {
  return (
    <DataTable
      caption={CAPTION[view]}
      columns={scoreColumns(login, view, topScore)}
      rows={rows}
      getKey={rowKey}
      rowLabel={rowName}
      rowExpansion={row => <ScoreDetails row={row} />}
      empty={empty}
    />
  );
}
