import { useQuery } from '@tanstack/react-query';

import { request } from '@/api';
import { createQueryKeys } from '@/lib';

import { overviewSchema } from './schemas';

const overviewKeys = createQueryKeys('analytics-overview');

export function useOverview(login: string) {
  return useQuery({
    queryKey: overviewKeys.detail(login),
    queryFn: ({ signal }) =>
      request({
        url: `/v1/organizations/${encodeURIComponent(login)}/analytics/overview`,
        signal,
        schema: overviewSchema,
      }),
    retry: false,
  });
}
