import 'server-only';

import { cache } from 'react';

import { isApiError, request } from '@/api';
import { serverClient } from '@/api/server';
import { syncStatusSchema, type SyncStatus } from '@/components/organizations/sync/schemas';
import type { OrgMode } from '@/components/shell/org-mode';

import { apiRoutes } from './routes';

// Reading sync status doubles as the access probe: a visitor who may not read the organization privately gets public mode.
export const getOrgAccess = cache(
  async (login: string): Promise<{ mode: OrgMode; sync?: SyncStatus }> => {
    try {
      const sync = await request({
        url: `${apiRoutes.org(login)}/sync`,
        client: await serverClient(),
        schema: syncStatusSchema,
      });
      return { mode: 'private', sync };
    } catch (error) {
      if (isApiError(error) && (error.status === 401 || error.status === 404)) {
        return { mode: 'public' };
      }
      // Any other failure keeps the private shell, where the client error handling takes over.
      return { mode: 'private' };
    }
  }
);
