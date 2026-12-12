import type { ReactNode } from 'react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render } from '@testing-library/react';
import { NuqsTestingAdapter, type OnUrlUpdateFunction } from 'nuqs/adapters/testing';

import { SignInProvider } from '@/components/auth';
import { TooltipProvider } from '@/components/ui';

interface Options {
  search?: string;
  onUrlUpdate?: OnUrlUpdateFunction;
  client?: QueryClient;
}

export function renderWithProviders(
  ui: ReactNode,
  { search = '', onUrlUpdate, client }: Options = {}
) {
  const queryClient = client ?? new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const result = render(
    <NuqsTestingAdapter searchParams={search} onUrlUpdate={onUrlUpdate} hasMemory>
      <QueryClientProvider client={queryClient}>
        <SignInProvider>
          <TooltipProvider>{ui}</TooltipProvider>
        </SignInProvider>
      </QueryClientProvider>
    </NuqsTestingAdapter>
  );
  return { ...result, client: queryClient };
}
