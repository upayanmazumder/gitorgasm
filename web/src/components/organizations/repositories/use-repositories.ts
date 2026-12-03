'use client';

import { useQuery } from '@tanstack/react-query';

import { request } from '@/api';
import { createQueryKeys } from '@/lib';

import { repositoriesSchema } from './schemas';

export const repositoryKeys = createQueryKeys('organization-repositories');

// Rows from another organization must never stand in for the one being loaded.
function filterLogin(queryKey: readonly unknown[] | undefined): unknown {
  const filters = queryKey?.[2];
  return typeof filters === 'object' && filters !== null && 'login' in filters
    ? filters.login
    : undefined;
}

export function useRepositories(
  login: string,
  q: string,
  cursor: string | null,
  syncedAt: string | null
) {
  return useQuery({
    queryKey: repositoryKeys.list({ login, q, cursor, syncedAt }),
    queryFn: ({ signal }) =>
      request({
        url: `/v1/organizations/${encodeURIComponent(login)}/repositories`,
        params: { q, limit: 50, ...(cursor ? { cursor } : {}) },
        signal,
        schema: repositoriesSchema,
      }),
    placeholderData: (previous, previousQuery) =>
      filterLogin(previousQuery?.queryKey) === login ? previous : undefined,
    retry: false,
    staleTime: 0,
    refetchOnWindowFocus: true,
  });
}
