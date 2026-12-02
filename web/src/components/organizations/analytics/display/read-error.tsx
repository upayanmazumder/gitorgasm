import { isApiError, isServiceUnavailable } from '@/api';
import { Button, LinkButton, StatusMessage } from '@/components/ui';

interface Props {
  error: unknown;
  retrying: boolean;
  onRetry: () => void;
}

export function isReadDenied(error: unknown): boolean {
  return (
    isApiError(error) && (error.status === 401 || error.status === 403 || error.status === 404)
  );
}

export function ReadError({ error, retrying, onRetry }: Props) {
  const signedOut = isApiError(error) && error.status === 401;
  const denied = isApiError(error) && (error.status === 403 || error.status === 404);
  const message = signedOut
    ? 'Your session ended. Sign in again to view activity.'
    : denied
      ? 'This organization or contributor is unavailable, or you no longer have access.'
      : isServiceUnavailable(error)
        ? 'Could not load activity. The service may be temporarily unavailable.'
        : 'Could not load activity. Try again.';

  return (
    <div className="space-y-4">
      <StatusMessage role="alert" tone="error">
        {message}
      </StatusMessage>
      <div className="flex flex-wrap gap-3">
        {signedOut && (
          <LinkButton native href="/api/v1/auth/login">
            Sign in with GitHub
          </LinkButton>
        )}
        <Button variant="outline" disabled={retrying} onClick={onRetry}>
          Try again
        </Button>
      </div>
    </div>
  );
}
