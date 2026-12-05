'use client';

import { PageBody } from '@/components/common';
import { ErrorView } from '@/components/not-found';

export default function OrganizationsError({ reset }: { error: Error; reset: () => void }) {
  return (
    <PageBody>
      <ErrorView onRetry={reset} />
    </PageBody>
  );
}
