import { keepPreviousData, useQuery, useQueryClient } from '@tanstack/react-query';

import { DEFAULT_PERIOD, periodRange, type Period } from '@/components/common';

import { overviewKeys, overviewQueryOptions } from './overview-query';

// The first read has no range, so the server's default window supplies the data_as_of that anchors every other period.
export function useOverview(login: string, period: Period) {
  const client = useQueryClient();
  const base = useQuery(overviewQueryOptions(login, {}));
  const anchor = base.data?.state.data_as_of ?? null;
  const ranged = useQuery({
    ...overviewQueryOptions(login, periodRange(period, anchor)),
    enabled: period !== DEFAULT_PERIOD && anchor !== null,
    placeholderData: keepPreviousData,
  });
  const selected = period === DEFAULT_PERIOD || anchor === null ? base : ranged;

  return {
    data: selected.data,
    error: selected.error,
    isPending: selected.isPending,
    isError: selected.isError,
    isFetching: selected.isFetching,
    // A publication moves the anchor, so every cached range must reload.
    refetch: () => client.invalidateQueries({ queryKey: overviewKeys.detail(login) }),
  };
}
