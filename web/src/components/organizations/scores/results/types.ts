import type { PerPage, TableSort } from '@/components/common';

import type { ScoreQuery, ScoreView } from '../data';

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
