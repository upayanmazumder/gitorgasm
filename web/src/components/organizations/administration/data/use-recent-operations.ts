import { keepPreviousData, queryOptions, useQuery } from '@tanstack/react-query';
import type { AxiosInstance } from 'axios';

import type { QueryParams } from '@/api/transport';

import { adminGet } from './admin-get';
import { operationKeys } from './keys';
import { isActive } from './operation-status';
import { operationsPageSchema } from './schemas';

type OperationParams = QueryParams<'/v2/organizations/{login}/administration/operations'>;

export function recentOperationsQueryOptions(
  login: string,
  params: OperationParams,
  axios?: AxiosInstance
) {
  // eslint-disable-next-line @tanstack/query/exhaustive-deps -- the key holds every request input; the transport only picks the origin
  return queryOptions({
    queryKey: operationKeys.list({ login, ...params }),
    queryFn: context =>
      adminGet(
        { ...context, axios },
        login,
        '/operations',
        operationsPageSchema,
        params satisfies OperationParams,
        'v2'
      ),
    staleTime: 0,
    retry: false,
  });
}

// The list never polls. The active receipt shows its live status from its own detail query. A window
// focus refreshes the list only while a row still reads as active, because closing a running receipt
// removes the only live status.
export function useRecentOperations(login: string, params: OperationParams) {
  return useQuery({
    ...recentOperationsQueryOptions(login, params),
    placeholderData: keepPreviousData,
    refetchOnWindowFocus: query => query.state.data?.data.some(isActive) ?? false,
  });
}
