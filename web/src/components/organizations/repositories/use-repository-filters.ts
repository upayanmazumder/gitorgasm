'use client';

import { parseAsInteger, parseAsStringLiteral, useQueryStates } from 'nuqs';

import { useSortParam } from '@/components/common';

import type { RepositoryKind, Visibility } from './types';

export const REPOSITORY_SORTS = ['name', 'pushed', 'stars'] as const;
export const VISIBILITIES = ['all', 'public', 'private'] as const;
export const KINDS = ['all', 'source', 'fork', 'archived'] as const;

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
