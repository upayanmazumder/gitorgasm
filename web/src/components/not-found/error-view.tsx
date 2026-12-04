'use client';

import { ErrorState } from '@/components/common';
import { Button } from '@/components/ui';

// Never show the thrown message: it can carry internal details.
export function ErrorView({ onRetry }: { onRetry: () => void }) {
  return (
    <ErrorState
      pose="fallen"
      title="Something broke"
      description="Try again. If it keeps happening, reload the page."
      action={<Button onClick={onRetry}>Try again</Button>}
    />
  );
}
