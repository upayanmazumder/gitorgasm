'use client';

import { useQuery } from '@tanstack/react-query';

import { request } from '@/api';
import { createQueryKeys } from '@/lib';

import { repositoriesSchema } from './schemas';

export const repositoryKeys = createQueryKeys('organization-repositories');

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
    retry: false,
    staleTime: 0,
    refetchOnWindowFocus: true,
  });
}
