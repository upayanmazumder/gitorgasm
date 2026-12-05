import { ErrorState, SERVICE_UNAVAILABLE } from '@/components/common';
import { Button } from '@/components/ui';

interface SessionErrorProps {
  unavailable: boolean;
  isRetrying: boolean;
  onRetry: () => void;
}

export function SessionError({ unavailable, isRetrying, onRetry }: SessionErrorProps) {
  return (
    <ErrorState
      title="Couldn't check your session"
      description={unavailable ? SERVICE_UNAVAILABLE : undefined}
      action={
        <Button variant="outline" onClick={onRetry} disabled={isRetrying}>
          {isRetrying ? 'Trying again…' : 'Try again'}
        </Button>
      }
    />
  );
}
