'use client';

import { useEffect, useRef } from 'react';
import { keepPreviousData, useQuery, useQueryClient, type QueryKey } from '@tanstack/react-query';

import { repositoriesQueryOptions, repositoryKeys } from './repositories-query';
import type { RepositoryParams } from './types';

// Rows from another organization must never stand in for the one being loaded.
function filterLogin(queryKey: QueryKey | undefined): unknown {
  const filters = queryKey?.[2];
  return typeof filters === 'object' && filters !== null && 'login' in filters
    ? filters.login
    : undefined;
}

// `syncedAt` is undefined until the sync status loads, so the first load never refetches twice.
export function useRepositories(
  login: string,
  params: RepositoryParams,
  syncedAt: string | null | undefined
) {
  const client = useQueryClient();
  const query = useQuery({
    ...repositoriesQueryOptions(login, params),
    placeholderData: (previous, previousQuery) =>
      filterLogin(previousQuery?.queryKey) === login ? keepPreviousData(previous) : undefined,
    retry: false,
    staleTime: 0,
    refetchOnWindowFocus: true,
  });

  const { page = 1, per_page: perPage, q, sort, order, visibility, kind } = params;
  const totalPages = query.data?.page.total_pages ?? 0;
  const settled = query.isSuccess && !query.isPlaceholderData;
  useEffect(() => {
    if (!settled || page >= totalPages) return;
    void client.prefetchQuery(
      repositoriesQueryOptions(login, {
        page: page + 1,
        per_page: perPage,
        q,
        sort,
        order,
        visibility,
        kind,
      })
    );
  }, [client, login, page, perPage, q, sort, order, visibility, kind, settled, totalPages]);

  const lastSynced = useRef(syncedAt);
  useEffect(() => {
    const previous = lastSynced.current;
    lastSynced.current = syncedAt;
    if (previous === undefined || previous === syncedAt) return;
    void client.invalidateQueries({ queryKey: repositoryKeys.list({ login }) });
  }, [client, login, syncedAt]);

  return query;
}
