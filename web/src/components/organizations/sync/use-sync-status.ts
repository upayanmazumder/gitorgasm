'use client';

import { useQuery, type UseQueryResult } from '@tanstack/react-query';

import { POLL_INTERVAL_MS } from '@/constants';
import { usePageVisible } from '@/hooks';

import { contributionWorkPending } from './processing';
import type { SyncStatus } from './schemas';
import { syncKeys, syncStatusQueryOptions } from './sync-query';

export type SyncStatusQuery = UseQueryResult<SyncStatus, Error>;
export { syncKeys };

export function peopleSyncPending(people: SyncStatus['people']) {
  return (
    people.last_started_at !== null &&
    (people.last_finished_at === null ||
      Date.parse(people.last_started_at) > Date.parse(people.last_finished_at))
  );
}

export function syncStatusPending(status: SyncStatus) {
  return (
    status.state === 'queued' ||
    status.state === 'running' ||
    peopleSyncPending(status.people) ||
    contributionWorkPending(status)
  );
}

export function useSyncStatus(login: string) {
  const visible = usePageVisible();

  return useQuery({
    ...syncStatusQueryOptions(login),
    // Server-seeded data is fresh; an immediate refetch could change it before the page hydrates.
    staleTime: POLL_INTERVAL_MS,
    refetchInterval: query =>
      visible &&
      query.state.status !== 'error' &&
      query.state.data &&
      syncStatusPending(query.state.data)
        ? POLL_INTERVAL_MS
        : false,
    refetchIntervalInBackground: false,
    refetchOnWindowFocus: true,
  });
}
