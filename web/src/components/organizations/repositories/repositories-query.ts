import { queryOptions } from '@tanstack/react-query';
import type { AxiosInstance } from 'axios';

import { request } from '@/api';
import type { QueryParams } from '@/api/transport';
import { apiRoutes, createQueryKeys } from '@/lib';

import { repositoriesSchema } from './schemas';

export const repositoryKeys = createQueryKeys('organization-repositories');

export type RepositoryParams = QueryParams<'/v1/organizations/{login}/repositories'>;

export function repositoriesQueryOptions(
  login: string,
  params: RepositoryParams,
  client?: AxiosInstance
) {
  // eslint-disable-next-line @tanstack/query/exhaustive-deps -- the key holds every request input; the transport only picks the origin
  return queryOptions({
    queryKey: repositoryKeys.list({ login, ...params }),
    queryFn: ({ signal }) =>
      request({
        url: `${apiRoutes.org(login)}/repositories`,
        params: params satisfies RepositoryParams,
        signal,
        schema: repositoriesSchema,
        client,
      }),
  });
}
