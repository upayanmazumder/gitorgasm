import { keepPreviousData, queryOptions, useQuery } from '@tanstack/react-query';
import type { AxiosInstance } from 'axios';

import type { QueryParams } from '@/api/transport';

import { adminGet } from './admin-get';
import { auditPageSchema } from './audit-schema';
import { auditKeys } from './keys';

type AuditParams = QueryParams<'/v1/organizations/{login}/administration/audit'>;

export function auditQueryOptions(login: string, params: AuditParams, axios?: AxiosInstance) {
  // eslint-disable-next-line @tanstack/query/exhaustive-deps -- the key holds every request input; the transport only picks the origin
  return queryOptions({
    queryKey: auditKeys.list({ login, ...params }),
    queryFn: context =>
      adminGet(
        { ...context, axios },
        login,
        '/audit',
        auditPageSchema,
        params satisfies AuditParams
      ),
    retry: false,
  });
}

export function useAudit(login: string, params: AuditParams) {
  return useQuery({ ...auditQueryOptions(login, params), placeholderData: keepPreviousData });
}
