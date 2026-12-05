import {
  parseAsInteger,
  parseAsNumberLiteral,
  parseAsString,
  parseAsStringLiteral,
  useQueryStates,
} from 'nuqs';

import { PER_PAGE_OPTIONS, type PerPage } from '@/components/common';

import type { ScoreView } from '../data';

export const SCORE_VIEWS = [
  'contributors',
  'repositories',
  'teams',
] as const satisfies readonly ScoreView[];

export function useScoreParams() {
  const [params, set] = useQueryStates(
    {
      view: parseAsStringLiteral(SCORE_VIEWS).withDefault('contributors'),
      page: parseAsInteger.withDefault(1),
      per_page: parseAsNumberLiteral(PER_PAGE_OPTIONS).withDefault(25),
      q: parseAsString.withDefault(''),
    },
    { history: 'replace' }
  );
  return {
    view: params.view,
    page: Math.max(1, params.page),
    perPage: params.per_page,
    q: params.q,
    setPage: (page: number) => set({ page }),
    setView: (view: ScoreView) => set({ view, page: 1 }),
    setPerPage: (perPage: PerPage) => set({ per_page: perPage, page: 1 }),
    setQ: (q: string) => set({ q, page: 1 }),
  };
}
