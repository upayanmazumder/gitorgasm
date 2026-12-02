import { useMutation } from '@tanstack/react-query';

import { request } from '@/api';

import { administrationPath } from './admin-get';
import { operationSchema } from './schemas';

export function useOperationActions(login: string) {
  const confirm = useMutation({
    mutationFn: async ({ id, idempotencyKey }: { id: string; idempotencyKey: string }) =>
      (
        await request({
          method: 'POST',
          url: administrationPath(login, `/operations/${encodeURIComponent(id)}/execute`, 'v2'),
          headers: { 'Idempotency-Key': idempotencyKey },
          timeout: 20_000,
          schema: operationSchema,
        })
      ).data,
    retry: 0,
  });
  const cancel = useMutation({
    mutationFn: async (id: string) =>
      (
        await request({
          method: 'POST',
          url: administrationPath(login, `/operations/${encodeURIComponent(id)}/cancel`, 'v2'),
          timeout: 20_000,
          schema: operationSchema,
        })
      ).data,
    retry: 0,
  });
  return { confirm, cancel };
}
