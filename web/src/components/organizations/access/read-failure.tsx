import { isApiError } from '@/api';
import { Button, LinkButton, StatusMessage } from '@/components/ui';

interface Props {
  error: unknown;
  retrying: boolean;
  onRetry: () => void;
}

export function ReadFailure({ error, retrying, onRetry }: Props) {
  const status = isApiError(error) ? error.status : null;
  const denied = status === 403 || status === 404;
  return (
    <div className="space-y-4">
      <StatusMessage role="alert" tone="error">
        {status === 401
          ? 'Sign in with GitHub to continue.'
          : denied
            ? 'This organization is unavailable to your account. Check your granted organizations or refresh GitHub access.'
            : 'Could not retrieve current data. The service or GitHub may be temporarily unavailable.'}
      </StatusMessage>
      <div className="flex flex-wrap gap-3">
        {status === 401 && (
          <LinkButton native href="/api/v1/auth/login">
            Sign in with GitHub
          </LinkButton>
        )}
        {denied && (
          <>
            <LinkButton href="/organizations" variant="outline">
              Your organizations
            </LinkButton>
            <LinkButton native href="/api/v1/auth/login" variant="outline">
              Refresh GitHub access
            </LinkButton>
          </>
        )}
        <Button variant="outline" disabled={retrying} onClick={onRetry}>
          Try again
        </Button>
      </div>
    </div>
  );
}
