'use client';

import { isServiceUnavailable } from '@/api';
import { LoadingCards } from '@/components/common';

import { OrganizationsSection } from '../directory';
import { SessionError } from './session-error';
import { SignInSection } from './sign-in-section';
import { useOrganizationAuthorization } from './use-organization-authorization';

export function OrganizationAuthorization() {
  const { session, organizations, signedOut } = useOrganizationAuthorization();

  if (session.isPending) return <LoadingCards count={3} />;
  if (session.isError)
    return (
      <SessionError
        unavailable={isServiceUnavailable(session.error)}
        isRetrying={session.isFetching}
        onRetry={() => void session.refetch()}
      />
    );
  if (signedOut) return <SignInSection />;
  if (!session.data) return null;

  return (
    <OrganizationsSection
      organizations={organizations.data}
      isPending={organizations.isPending}
      hasError={organizations.isError}
      isUnavailable={isServiceUnavailable(organizations.error)}
      isRetrying={organizations.isFetching}
      onRetry={() => void organizations.refetch()}
    />
  );
}
