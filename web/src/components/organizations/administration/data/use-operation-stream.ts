import { useEffect } from 'react';
import { useQueryClient } from '@tanstack/react-query';

import { usePageVisible } from '@/hooks';

import { subscribeToOperation } from './operation-stream';

export function useOperationStream(
  login: string,
  id: string | null,
  enabled: boolean,
  onHealthy: (key: string | null) => void
) {
  const client = useQueryClient();
  const visible = usePageVisible();
  useEffect(() => {
    if (!enabled || !id || !visible) return;
    return subscribeToOperation(client, login, id, healthy =>
      onHealthy(healthy ? `${login}/${id}` : null)
    );
  }, [client, login, id, enabled, visible, onHealthy]);
}
