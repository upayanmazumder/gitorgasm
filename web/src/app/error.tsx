'use client';

import { PageBody } from '@/components/common';
import { ErrorView } from '@/components/not-found';

export default function RootError({ reset }: { error: Error; reset: () => void }) {
  return (
    <main id="main" className="flex min-h-svh items-center">
      <PageBody width="narrow">
        <ErrorView onRetry={reset} />
      </PageBody>
    </main>
  );
}
