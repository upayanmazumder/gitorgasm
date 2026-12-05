'use client';

import { parseAsInteger, parseAsStringLiteral, useQueryStates } from 'nuqs';

import { useSortParam } from '@/components/common';

export const REPOSITORY_SORTS = ['name', 'pushed', 'stars'] as const;
export const VISIBILITIES = ['all', 'public', 'private'] as const;
export const KINDS = ['all', 'source', 'fork', 'archived'] as const;

export type Visibility = (typeof VISIBILITIES)[number];
export type RepositoryKind = (typeof KINDS)[number];

export function useRepositoryFilters() {
  const sort = useSortParam(REPOSITORY_SORTS, { key: 'name', order: 'asc' });
  const [filters, setFilters] = useQueryStates(
    {
      visibility: parseAsStringLiteral(VISIBILITIES).withDefault('all'),
      kind: parseAsStringLiteral(KINDS).withDefault('all'),
      page: parseAsInteger,
    },
    { history: 'replace' }
  );
  return {
    sort,
    visibility: filters.visibility,
    kind: filters.kind,
    setVisibility: (visibility: Visibility) => setFilters({ visibility, page: null }),
    setKind: (kind: RepositoryKind) => setFilters({ kind, page: null }),
  };
}
