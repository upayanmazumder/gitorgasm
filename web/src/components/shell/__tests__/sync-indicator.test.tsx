import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { renderToString } from 'react-dom/server';
import { describe, expect, it } from 'vitest';

import { syncStatusQueryOptions } from '@/components/organizations/sync';
import { TooltipProvider } from '@/components/ui';
import { syncStatus } from '@/test/fixtures/sync';

import { SyncIndicator } from '../sync-indicator';

// The layout seeds sync status above the shell, so the pill is part of the server HTML and does not
// pop in after hydration.
describe('SyncIndicator', () => {
  it('renders the seeded status on the server', () => {
    const client = new QueryClient();
    client.setQueryData(syncStatusQueryOptions('acme').queryKey, syncStatus());
    const html = renderToString(
      <QueryClientProvider client={client}>
        <TooltipProvider>
          <SyncIndicator login="acme" />
        </TooltipProvider>
      </QueryClientProvider>
    );
    expect(html).toContain('Up to date');
  });
});
