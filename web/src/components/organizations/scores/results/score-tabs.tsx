'use client';

import {
  Pagination,
  SearchField,
  TableToolbar,
  useSearchParam,
  type PerPage,
  type TableSort,
} from '@/components/common';
import { Badge, Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui';
import { formatCount } from '@/utils/number';

import { canonical, type ScoreQuery, type ScoreResult, type ScoreView } from '../data';
import { BoardEmpty } from './board-empty';
import { ScoreBoard } from './score-board';
import { useTopScore } from './use-top-score';

const VIEWS: { value: ScoreView; label: string }[] = [
  { value: 'contributors', label: 'Contributors' },
  { value: 'repositories', label: 'Repositories' },
  { value: 'teams', label: 'Teams' },
];

export interface BoardControls {
  view: ScoreView;
  q: string;
  sort: TableSort;
  applied: ScoreQuery | null;
  onViewChange: (view: ScoreView) => void;
  onPageChange: (page: number) => void;
  onPerPageChange: (perPage: PerPage) => void;
  onShowLastYear: () => void;
}

interface Props {
  login: string;
  result: ScoreResult;
  controls: BoardControls;
}

export function ScoreTabs({ login, result, controls }: Props) {
  const { view, q, sort, applied } = controls;
  const search = useSearchParam();
  const scope = [view, q, sort.key, sort.order, applied ? canonical(applied) : ''].join('|');
  const topScore = useTopScore(scope, result.page.page, result.data);
  return (
    <Tabs
      value={view}
      onValueChange={next =>
        controls.onViewChange(VIEWS.find(v => v.value === next)?.value ?? view)
      }
    >
      <TabsList>
        {VIEWS.map(item => (
          <TabsTrigger key={item.value} value={item.value}>
            {item.label}
            <Badge variant="secondary" className="tabular">
              {formatCount(result.totals[item.value])}
            </Badge>
          </TabsTrigger>
        ))}
      </TabsList>
      <TabsContent value={view} className="space-y-3 pt-2">
        <TableToolbar>
          <SearchField
            label="Find in table"
            value={search.text}
            updating={search.pending}
            onChange={search.setText}
            onClear={search.clear}
          />
        </TableToolbar>
        <ScoreBoard
          login={login}
          view={view}
          rows={result.data}
          topScore={topScore}
          sort={sort}
          mode="private"
          empty={
            <BoardEmpty
              login={login}
              period={result.period}
              q={q}
              onShowLastYear={controls.onShowLastYear}
            />
          }
        />
        {result.page.total_pages > 0 && (
          <Pagination
            info={result.page}
            onPageChange={controls.onPageChange}
            onPerPageChange={controls.onPerPageChange}
          />
        )}
      </TabsContent>
    </Tabs>
  );
}
