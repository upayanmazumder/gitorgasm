'use client';

import { parseAsInteger, parseAsNumberLiteral, useQueryStates } from 'nuqs';

import { DEFAULT_PER_PAGE, PER_PAGE_OPTIONS } from './constants';

export function usePageParams() {
  const [params, setParams] = useQueryStates(
    {
      page: parseAsInteger.withDefault(1),
      per_page: parseAsNumberLiteral(PER_PAGE_OPTIONS).withDefault(DEFAULT_PER_PAGE),
    },
    { history: 'replace' }
  );
  return {
    page: Math.max(1, params.page),
    perPage: params.per_page,
    setPage: (page: number) => setParams({ page }),
    setPerPage: (perPage: (typeof PER_PAGE_OPTIONS)[number]) =>
      setParams({ per_page: perPage, page: 1 }),
  };
}
