import { isServiceUnavailable } from '@/api';
import { ErrorState, SERVICE_UNAVAILABLE } from '@/components/common';
import { Button } from '@/components/ui';

interface Props {
  error: unknown;
  retrying: boolean;
  onRetry: () => void;
}

export function PublicReadError({ error, retrying, onRetry }: Props) {
  return (
    <ErrorState
      title={
        isServiceUnavailable(error) ? SERVICE_UNAVAILABLE : 'Could not load public data. Try again.'
      }
      action={
        <Button variant="outline" disabled={retrying} onClick={onRetry}>
          Try again
        </Button>
      }
    />
  );
}
