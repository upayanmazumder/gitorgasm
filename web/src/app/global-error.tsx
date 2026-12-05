'use client';

import { PageBody } from '@/components/common';
import { ErrorView } from '@/components/not-found';

// Replaces the root layout, so it brings its own document and no providers.
export default function GlobalError({ reset }: { error: Error; reset: () => void }) {
  return (
    <html lang="en">
      <body className="min-h-svh bg-background">
        <main id="main" className="flex min-h-svh items-center">
          <PageBody width="narrow">
            <ErrorView onRetry={reset} />
          </PageBody>
        </main>
      </body>
    </html>
  );
}
