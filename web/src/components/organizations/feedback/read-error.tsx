import { isApiError, readFailure } from '@/api';
import { Button, LinkButton, StatusMessage } from '@/components/ui';

interface Props {
  error: unknown;
  subject: string;
  org: string;
  retrying: boolean;
  onRetry: () => void;
  retryLabel?: string;
  rateLimited?: string;
}

// Guards stale content: a refused or expired read must not keep showing earlier rows.
export function isReadDenied(error: unknown): boolean {
  return (
    isApiError(error) && (error.status === 401 || error.status === 403 || error.status === 404)
  );
}

export function ReadError({
  error,
  subject,
  org,
  retrying,
  onRetry,
  retryLabel = 'Try again',
  rateLimited,
}: Props) {
  const failure = readFailure(error, subject, org, rateLimited);
  return (
    <div className="space-y-4">
      <StatusMessage role="alert" tone="error">
        {failure.message}
      </StatusMessage>
      <div className="flex flex-wrap gap-3">
        {failure.signIn && (
          <LinkButton native href="/api/v1/auth/login">
            Sign in with GitHub
          </LinkButton>
        )}
        {failure.denied && (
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
          {retryLabel}
        </Button>
      </div>
    </div>
  );
}
