'use client';

import { useQuery } from '@tanstack/react-query';

import { request } from '@/api';
import { createQueryKeys } from '@/lib';

import { installationAccessSchema } from './schemas';

const accessKeys = createQueryKeys('installation-access');

export function useInstallationAccess(login: string) {
  return useQuery({
    queryKey: accessKeys.detail(login),
    queryFn: ({ signal }) =>
      request({
        url: `/v1/organizations/${encodeURIComponent(login)}/access`,
        signal,
        schema: installationAccessSchema,
      }),
    retry: false,
    staleTime: 0,
    refetchOnWindowFocus: true,
  });
}
