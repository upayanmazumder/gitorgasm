import { queryOptions } from '@tanstack/react-query';
import type { AxiosInstance } from 'axios';

import { request } from '@/api';
import { apiRoutes, createQueryKeys } from '@/lib';

import { syncStatusSchema } from './schemas';

export const syncKeys = createQueryKeys('organization-sync');

export function syncStatusQueryOptions(login: string, client?: AxiosInstance) {
  // eslint-disable-next-line @tanstack/query/exhaustive-deps -- the transport only picks the origin
  return queryOptions({
    queryKey: syncKeys.detail(login),
    queryFn: ({ signal }) =>
      request({
        url: `${apiRoutes.org(login)}/sync`,
        signal,
        schema: syncStatusSchema,
        client,
      }),
    retry: false,
  });
}
