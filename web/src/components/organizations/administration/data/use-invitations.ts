import { useInfiniteQuery } from '@tanstack/react-query';

import type { QueryParams } from '@/api/transport';

import { adminGet } from './admin-get';
import { invitationKeys } from './keys';
import { invitationsPageSchema } from './schemas';

export function useInvitations(login: string) {
  return useInfiniteQuery({
    queryKey: invitationKeys.list({ login }),
    queryFn: context =>
      adminGet(context, login, '/invitations', invitationsPageSchema, {
        page: context.pageParam,
        per_page: 100,
      } satisfies QueryParams<'/v1/organizations/{login}/administration/invitations'>),
    initialPageParam: 1,
    getNextPageParam: last =>
      last.page.page < last.page.total_pages ? last.page.page + 1 : undefined,
    staleTime: 60_000,
    refetchOnWindowFocus: false,
    retry: false,
  });
}
