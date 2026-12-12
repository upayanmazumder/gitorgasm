import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render } from '@testing-library/react';
import { vi } from 'vitest';

import { useOperation } from '@/components/organizations/administration/data/use-operation';

export class ReceiptSource extends EventTarget {
  static instances: ReceiptSource[] = [];
  readonly close = vi.fn();
  onopen: (() => void) | null = null;
  onerror: (() => void) | null = null;

  constructor(readonly url: string) {
    super();
    ReceiptSource.instances.push(this);
  }

  receipt(value: unknown) {
    this.dispatchEvent(new MessageEvent('receipt', { data: JSON.stringify(value) }));
  }
}

function Receipt({ id }: { id: string }) {
  const operation = useOperation('acme', id);
  return <p role="status">{operation.data?.status ?? 'Loading'}</p>;
}

export function renderReceipt(id: string) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const view = render(
    <QueryClientProvider client={client}>
      <Receipt id={id} />
    </QueryClientProvider>
  );
  return {
    ...view,
    client,
    changeReceipt: (next: string) =>
      view.rerender(
        <QueryClientProvider client={client}>
          <Receipt id={next} />
        </QueryClientProvider>
      ),
  };
}
