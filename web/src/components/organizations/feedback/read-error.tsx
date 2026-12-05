'use client';

import { isApiError, readFailure } from '@/api';
import { SignInButton, useCurrentPath } from '@/components/auth';
import { ErrorState } from '@/components/common';
import { Button, LinkButton } from '@/components/ui';
import { routes } from '@/lib/routes';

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
  const refreshHref = routes.auth.login(useCurrentPath());

  if (failure.notFound) {
    return (
      <ErrorState
        pose="shrug"
        title={failure.message}
        action={
          <div className="flex flex-wrap items-center justify-center gap-2">
            <LinkButton href={routes.organizations}>Your organizations</LinkButton>
            <LinkButton variant="outline" native href={refreshHref}>
              Refresh GitHub access
            </LinkButton>
          </div>
        }
      />
    );
  }

  if (failure.signIn || failure.denied) {
    return (
      <ErrorState
        pose="shrug"
        title={failure.message}
        action={
          failure.signIn ? (
            <SignInButton>Sign in again</SignInButton>
          ) : (
            <LinkButton native href={refreshHref}>
              Refresh GitHub access
            </LinkButton>
          )
        }
      />
    );
  }

  return (
    <ErrorState
      title={failure.message}
      action={
        <Button variant="outline" disabled={retrying} onClick={onRetry}>
          {retrying ? 'Trying again…' : retryLabel}
        </Button>
      }
    />
  );
}
