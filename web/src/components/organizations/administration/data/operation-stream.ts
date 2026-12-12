import type { QueryClient } from '@tanstack/react-query';

import { administrationPath } from './admin-get';
import { operationDetailKey } from './keys';
import { invalidateSettledOperation } from './operation-cache';
import { isActive } from './operation-status';
import { operationReceiptSchema } from './schemas';
import type { Operation } from './types';

export function subscribeToOperation(
  client: QueryClient,
  login: string,
  id: string,
  onHealthy: (healthy: boolean) => void
) {
  if (typeof EventSource === 'undefined') return;
  let disposed = false;
  let source: EventSource;
  try {
    source = new EventSource(`/api${administrationPath(login, `/operations/${id}/events`, 'v2')}`);
  } catch {
    onHealthy(false);
    return;
  }
  const close = () => {
    if (disposed) return;
    disposed = true;
    source.close();
    onHealthy(false);
  };
  source.onopen = () => {
    if (!disposed) onHealthy(false);
  };
  source.onerror = () => {
    if (!disposed) onHealthy(false);
  };
  source.addEventListener('receipt', event => {
    if (disposed || !(event instanceof MessageEvent)) return;
    let value: unknown;
    try {
      value = JSON.parse(event.data as string);
    } catch {
      close();
      return;
    }
    const receipt = operationReceiptSchema.safeParse(value);
    if (!receipt.success || receipt.data.id !== id) {
      close();
      return;
    }
    const key = operationDetailKey(login, id);
    const previous = client.getQueryData<Operation>(key);
    // A slower fallback GET must not replace a newer streamed snapshot.
    void client.cancelQueries({ queryKey: key, exact: true });
    client.setQueryData(key, receipt.data);
    invalidateSettledOperation(client, login, receipt.data, previous);
    onHealthy(true);
    if (!isActive(receipt.data)) close();
  });
  source.addEventListener('end', close);
  return close;
}
