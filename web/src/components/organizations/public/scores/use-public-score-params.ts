'use client';

import { parseAsInteger, parseAsString, parseAsStringLiteral, useQueryStates } from 'nuqs';

import { usePageParams, useSortParam } from '@/components/common';

import { SCORE_SORTS } from '../../scores/state/use-score-params';

const PUBLIC_VIEWS = ['contributors', 'repositories'] as const;

export type PublicScoreView = (typeof PUBLIC_VIEWS)[number];

// Public boards have no team view, so the URL accepts only the two the API serves.
export function usePublicScoreParams() {
  const [{ view, q }, setParams] = useQueryStates(
    {
      view: parseAsStringLiteral(PUBLIC_VIEWS).withDefault('contributors'),
      q: parseAsString.withDefault(''),
      page: parseAsInteger,
    },
    { history: 'replace' }
  );
  const pages = usePageParams();
  const { sort, order, setSort } = useSortParam(SCORE_SORTS, { key: 'rank', order: 'asc' });
  return {
    view,
    q,
    page: pages.page,
    perPage: pages.perPage,
    sort,
    order,
    setPage: pages.setPage,
    setPerPage: pages.setPerPage,
    setSort,
    setView: (next: PublicScoreView) => setParams({ view: next, page: null }),
  };
}
