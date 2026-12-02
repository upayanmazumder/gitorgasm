import { useInfiniteQuery } from '@tanstack/react-query';

import { adminGet } from './admin-get';
import { auditPageSchema } from './audit-schema';
import { auditKeys } from './keys';

export function useAudit(login: string) {
  return useInfiniteQuery({
    queryKey: auditKeys.detail(login),
    queryFn: context =>
      adminGet(context, login, '/audit', auditPageSchema, { cursor: context.pageParam }),
    initialPageParam: null as string | null,
    getNextPageParam: last => last.next_cursor ?? undefined,
    retry: false,
  });
}
