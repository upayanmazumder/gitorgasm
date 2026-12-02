'use client';

import { useEffect, useState } from 'react';
import { useQuery, type UseQueryResult } from '@tanstack/react-query';

import { request } from '@/api';
import { createQueryKeys } from '@/lib';

import { syncStatusSchema, type SyncStatus } from './schemas';

export type SyncStatusQuery = UseQueryResult<SyncStatus, Error>;
export const syncKeys = createQueryKeys('organization-sync');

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
    status.scoring.pending_work ||
    status.scoring.generation > status.scoring.scored_generation
  );
}

export function useSyncStatus(login: string) {
  const [visible, setVisible] = useState(true);
  useEffect(() => {
    const update = () => setVisible(document.visibilityState === 'visible');
    update();
    document.addEventListener('visibilitychange', update);
    return () => document.removeEventListener('visibilitychange', update);
  }, []);

  return useQuery({
    queryKey: syncKeys.detail(login),
    queryFn: ({ signal }) =>
      request({
        url: `/v1/organizations/${encodeURIComponent(login)}/sync`,
        signal,
        schema: syncStatusSchema,
      }),
    retry: false,
    staleTime: 0,
    refetchInterval: query =>
      visible &&
      query.state.status !== 'error' &&
      query.state.data &&
      syncStatusPending(query.state.data)
        ? 3_000
        : false,
    refetchIntervalInBackground: false,
    refetchOnWindowFocus: true,
  });
}
