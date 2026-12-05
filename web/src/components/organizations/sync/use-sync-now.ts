'use client';

import { useMutation, useQueryClient } from '@tanstack/react-query';

import { request } from '@/api';
import { apiRoutes } from '@/lib';

import { syncAcceptedSchema } from './schemas';
import { syncKeys } from './use-sync-status';

export function useSyncNow(login: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: () =>
      request({
        method: 'POST',
        url: `${apiRoutes.org(login)}/sync`,
        schema: syncAcceptedSchema,
      }),
    onSuccess: () => client.invalidateQueries({ queryKey: syncKeys.detail(login) }),
  });
}
