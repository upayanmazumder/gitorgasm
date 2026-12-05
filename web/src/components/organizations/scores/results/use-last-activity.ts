import { useQueryClient } from '@tanstack/react-query';

import { overviewKeys } from '../../analytics/data';

interface CachedOverview {
  last_activity_at?: string | null;
}

// Reads whatever overview the analytics screens already cached; null when none is.
export function useLastActivity(login: string): string | null {
  const client = useQueryClient();
  const cached = client.getQueriesData<CachedOverview>({ queryKey: overviewKeys.detail(login) });
  for (const [, data] of cached) {
    if (data?.last_activity_at) return data.last_activity_at;
  }
  return null;
}
