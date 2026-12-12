import { queryOptions } from '@tanstack/react-query';
import type { AxiosInstance } from 'axios';

import { request } from '@/api';
import { apiRoutes, createQueryKeys } from '@/lib';

import { repositoriesSchema } from './schemas';
import type { RepositoryParams } from './types';

export const repositoryKeys = createQueryKeys('organization-repositories');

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
