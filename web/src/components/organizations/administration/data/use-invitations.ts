import { useInfiniteQuery } from '@tanstack/react-query';

import { adminGet } from './admin-get';
import { invitationKeys } from './keys';
import { invitationsPageSchema } from './schemas';

export function useInvitations(login: string) {
  return useInfiniteQuery({
    queryKey: invitationKeys.list({ login }),
    queryFn: context =>
      adminGet(context, login, '/invitations', invitationsPageSchema, {
        cursor: context.pageParam,
      }),
    initialPageParam: null as string | null,
    getNextPageParam: last => last.next_cursor ?? undefined,
    staleTime: 60_000,
    refetchOnWindowFocus: false,
    retry: false,
  });
}
