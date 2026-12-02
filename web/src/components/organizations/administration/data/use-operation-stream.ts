import { useEffect, useSyncExternalStore } from 'react';
import { focusManager, useQueryClient } from '@tanstack/react-query';

import { subscribeToOperation } from './operation-stream';

function subscribeVisibility(notify: () => void) {
  document.addEventListener('visibilitychange', notify);
  const unsubscribe = focusManager.subscribe(notify);
  return () => {
    document.removeEventListener('visibilitychange', notify);
    unsubscribe();
  };
}

export function useOperationStream(
  login: string,
  id: string | null,
  enabled: boolean,
  onHealthy: (key: string | null) => void
) {
  const client = useQueryClient();
  const visible = useSyncExternalStore(
    subscribeVisibility,
    () => document.visibilityState !== 'hidden' && focusManager.isFocused(),
    () => false
  );
  useEffect(() => {
    if (!enabled || !id || !visible) return;
    return subscribeToOperation(client, login, id, healthy =>
      onHealthy(healthy ? `${login}/${id}` : null)
    );
  }, [client, login, id, enabled, visible, onHealthy]);
}
