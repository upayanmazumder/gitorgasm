import { useQuery } from '@tanstack/react-query';
import * as z from 'zod';

import { isApiError, request } from '@/api';
import type { QueryParams } from '@/api/transport';
import { pageInfoSchema } from '@/components/common';
import { apiRoutes, createQueryKeys } from '@/lib';

const ownerKeys = createQueryKeys('organization-owner');
const ownerDirectorySchema = z.object({
  data: z.array(z.object({ id: z.number().int().positive(), login: z.string() })),
  page: pageInfoSchema,
});
const deniedOwnerCodes: Partial<Record<string, true>> = {
  not_owner: true,
  unsupported_account: true,
  installation_suspended: true,
};

export function useOwnerAccess(login: string) {
  return useQuery({
    queryKey: ownerKeys.detail(login),
    queryFn: async ({ signal }) => {
      try {
        // This existing read uses CheckOwner, independent of Members write.
        // A write-capability failure alone does not establish current ownership.
        await request({
          url: `${apiRoutes.org(login)}/administration/members`,
          params: {
            page: 1,
            per_page: 10,
          } satisfies QueryParams<'/v1/organizations/{login}/administration/members'>,
          signal,
          schema: ownerDirectorySchema,
        });
        return true;
      } catch (error) {
        if (isApiError(error) && error.status === 403 && deniedOwnerCodes[error.code ?? '']) {
          return false;
        }
        throw error;
      }
    },
    retry: false,
    staleTime: 0,
    refetchOnWindowFocus: true,
  });
}
