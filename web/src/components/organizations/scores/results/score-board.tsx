import type { ReactNode } from 'react';

import { DataTable, type TableSort } from '@/components/common';
import type { OrgMode } from '@/components/shell/org-mode';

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
  sort: TableSort;
  mode: OrgMode;
  empty: ReactNode;
}

const rowKey = (row: ScoreRow) =>
  'userId' in row ? String(row.userId) : 'repoName' in row ? row.repoName : row.teamSlug;

export function ScoreBoard({ login, view, rows, topScore, sort, mode, empty }: Props) {
  return (
    <DataTable
      caption={CAPTION[view]}
      columns={scoreColumns(login, view, topScore, mode)}
      rows={rows}
      getKey={rowKey}
      rowLabel={rowName}
      rowExpansion={row => <ScoreDetails row={row} />}
      empty={empty}
      sort={sort}
    />
  );
}
