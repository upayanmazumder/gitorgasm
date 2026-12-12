import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';

import { isServiceUnavailable } from '@/api';
import { POLL_INTERVAL_MS } from '@/constants';

import { adminGet } from './admin-get';
import { operationDetailKey } from './keys';
import { invalidateSettledOperation } from './operation-cache';
import { isActive } from './operation-status';
import { operationSchema } from './schemas';
import type { Operation } from './types';
import { useOperationStream } from './use-operation-stream';

// Matches the operation id pattern in contracts/openapi/components/administration.yaml.
const RECEIPT_ID = /^[A-Za-z0-9_-]{43}$/;

export function isReceiptId(value: string | null): value is string {
  return value !== null && RECEIPT_ID.test(value);
}

function shouldPoll({ data, error }: { data: Operation | undefined; error: unknown }) {
  if (!data || !isActive(data)) return false;
  return error === null || isServiceUnavailable(error);
}

export function useOperation(login: string, id: string | null) {
  const [healthyStream, setHealthyStream] = useState<string | null>(null);
  const query = useQuery({
    queryKey: operationDetailKey(login, id ?? ''),
    queryFn: async context => {
      const previous = context.client.getQueryData<Operation>(context.queryKey);
      const { data } = await adminGet(
        context,
        login,
        `/operations/${id}`,
        operationSchema,
        undefined,
        'v2'
      );
      invalidateSettledOperation(context.client, login, data, previous);
      return data;
    },
    enabled: isReceiptId(id),
    retry: false,
    staleTime: query => (query.state.data && !isActive(query.state.data) ? Infinity : 0),
    refetchOnWindowFocus: healthyStream !== `${login}/${id}`,
    refetchInterval: query =>
      healthyStream !== `${login}/${id}` && shouldPoll(query.state) ? POLL_INTERVAL_MS : false,
    refetchIntervalInBackground: false,
  });
  useOperationStream(
    login,
    id,
    isReceiptId(id) && shouldPoll({ data: query.data, error: query.error }),
    setHealthyStream
  );
  return query;
}
