'use client';

import { useMutation } from '@tanstack/react-query';

import { request } from '@/api';
import { apiRoutes } from '@/lib';

import { publicReportStatusSchema } from './schemas';
import type { PublicReportStatus } from './types';

// Resolves with the report row (200 fresh, 202 queued or collecting); non-2xx rejects with ApiError.
export function useRequestReport() {
  return useMutation({
    mutationFn: (login: string): Promise<PublicReportStatus> =>
      request({
        method: 'POST',
        url: `${apiRoutes.publicOrg(login)}/report`,
        schema: publicReportStatusSchema,
      }),
  });
}
