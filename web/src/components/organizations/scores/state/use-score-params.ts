import {
  parseAsInteger,
  parseAsNumberLiteral,
  parseAsString,
  parseAsStringLiteral,
  useQueryStates,
} from 'nuqs';

import { PER_PAGE_OPTIONS, type PerPage, type SortOrder } from '@/components/common';

import type { ScoreView } from '../data';

export const SCORE_VIEWS = [
  'contributors',
  'repositories',
  'teams',
] as const satisfies readonly ScoreView[];

export const SCORE_SORTS = [
  'rank',
  'name',
  'commits',
  'pull_requests',
  'reviews',
  'issues',
  'lines',
] as const;

export function useScoreParams() {
  const [params, set] = useQueryStates(
    {
      view: parseAsStringLiteral(SCORE_VIEWS).withDefault('contributors'),
      page: parseAsInteger.withDefault(1),
      per_page: parseAsNumberLiteral(PER_PAGE_OPTIONS).withDefault(25),
      q: parseAsString.withDefault(''),
      sort: parseAsStringLiteral(SCORE_SORTS).withDefault('rank'),
      order: parseAsStringLiteral(['asc', 'desc'] as const).withDefault('asc'),
    },
    { history: 'replace' }
  );
  return {
    view: params.view,
    page: Math.max(1, params.page),
    perPage: params.per_page,
    q: params.q,
    sort: params.sort,
    order: params.order,
    setPage: (page: number) => set({ page }),
    setView: (view: ScoreView) => set({ view, page: 1 }),
    setPerPage: (perPage: PerPage) => set({ per_page: perPage, page: 1 }),
    // Column keys arrive as plain strings from the table, so unknown ones are ignored.
    setSort: (key: string, order: SortOrder) => {
      const sort = SCORE_SORTS.find(candidate => candidate === key);
      if (sort) void set({ sort, order, page: 1 });
    },
  };
}
