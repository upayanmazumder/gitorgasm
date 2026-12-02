import { useQuery } from '@tanstack/react-query';
import * as z from 'zod';

import { isApiError, request } from '@/api';
import { createQueryKeys } from '@/lib';

const ownerKeys = createQueryKeys('organization-owner');
const ownerDirectorySchema = z.object({
  data: z.array(z.object({ id: z.number().int().positive(), login: z.string() })),
  next_cursor: z.string().nullable(),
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
          url: `/v1/organizations/${encodeURIComponent(login)}/administration/members`,
          params: { limit: 1 },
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
