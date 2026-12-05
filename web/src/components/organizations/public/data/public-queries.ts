import { keepPreviousData, queryOptions } from '@tanstack/react-query';
import type { AxiosInstance } from 'axios';

import { request } from '@/api';
import type { QueryParams } from '@/api/transport';
import { apiRoutes, createQueryKeys } from '@/lib';

import {
  publicOrganizationSchema,
  publicOverviewSchema,
  publicRepositoriesSchema,
  publicScoresSchemaFor,
} from './schemas';

export const publicKeys = createQueryKeys('public-organization');

export type PublicRepositoryParams = QueryParams<'/v1/public/organizations/{login}/repositories'>;
export type PublicScoreParams = QueryParams<'/v1/public/organizations/{login}/scores'> & {
  view: 'contributors' | 'repositories';
};

export function publicOrganizationQueryOptions(login: string, client?: AxiosInstance) {
  // eslint-disable-next-line @tanstack/query/exhaustive-deps -- the transport only picks the origin
  return queryOptions({
    queryKey: publicKeys.detail(login),
    queryFn: ({ signal }) =>
      request({
        url: apiRoutes.publicOrg(login),
        signal,
        schema: publicOrganizationSchema,
        client,
      }),
    retry: false,
  });
}

export function publicOverviewQueryOptions(login: string, client?: AxiosInstance) {
  // eslint-disable-next-line @tanstack/query/exhaustive-deps -- the transport only picks the origin
  return queryOptions({
    queryKey: publicKeys.list({ login, resource: 'overview' }),
    queryFn: ({ signal }) =>
      request({
        url: `${apiRoutes.publicOrg(login)}/overview`,
        signal,
        schema: publicOverviewSchema,
        client,
      }),
    retry: false,
  });
}

export function publicRepositoriesQueryOptions(
  login: string,
  params: PublicRepositoryParams,
  client?: AxiosInstance
) {
  // eslint-disable-next-line @tanstack/query/exhaustive-deps -- the key holds every request input; the transport only picks the origin
  return queryOptions({
    queryKey: publicKeys.list({ login, resource: 'repositories', ...params }),
    queryFn: ({ signal }) =>
      request({
        url: `${apiRoutes.publicOrg(login)}/repositories`,
        params: params satisfies PublicRepositoryParams,
        signal,
        schema: publicRepositoriesSchema,
        client,
      }),
    placeholderData: keepPreviousData,
    retry: false,
  });
}

export function publicScoresQueryOptions(
  login: string,
  { view, ...params }: PublicScoreParams,
  client?: AxiosInstance
) {
  // eslint-disable-next-line @tanstack/query/exhaustive-deps -- the key holds every request input; the transport only picks the origin
  return queryOptions({
    queryKey: publicKeys.list({ login, resource: 'scores', view, ...params }),
    queryFn: ({ signal }) =>
      request({
        url: `${apiRoutes.publicOrg(login)}/scores`,
        params: { view, ...params } satisfies PublicScoreParams,
        signal,
        schema: publicScoresSchemaFor(view),
        client,
      }),
    placeholderData: keepPreviousData,
    retry: false,
  });
}
