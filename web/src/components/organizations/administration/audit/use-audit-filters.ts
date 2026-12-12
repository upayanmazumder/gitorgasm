'use client';

import { parseAsInteger, parseAsStringLiteral, useQueryStates } from 'nuqs';

import { useSortParam } from '@/components/common';

import { AUDIT_ACTIONS } from './audit-actions';
import type { AuditActionFilter } from './types';

const ACTIONS = ['all', ...AUDIT_ACTIONS] as const;

export function useAuditFilters() {
  // Occurrence time is the only sortable column, so `sort` has one key and `order` carries the direction.
  const sort = useSortParam(['occurred'] as const, { key: 'occurred', order: 'desc' });
  const [filters, setFilters] = useQueryStates(
    { action: parseAsStringLiteral(ACTIONS).withDefault('all'), page: parseAsInteger },
    { history: 'replace' }
  );
  return {
    order: sort.order,
    setSort: sort.setSort,
    action: filters.action,
    setAction: (action: AuditActionFilter) => setFilters({ action, page: null }),
  };
}
