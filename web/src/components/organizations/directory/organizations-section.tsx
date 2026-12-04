import { ErrorState, LoadingCards } from '@/components/common';
import { Button } from '@/components/ui';

import type { Organization } from '../model';
import { EmptyOrganizations } from './empty-organizations';
import { OrganizationGrid } from './organization-grid';

interface OrganizationsSectionProps {
  organizations: readonly Organization[] | undefined;
  isPending: boolean;
  hasError: boolean;
  isUnavailable: boolean;
  isRetrying: boolean;
  onRetry: () => void;
}

export function OrganizationsSection({
  organizations,
  isPending,
  hasError,
  isUnavailable,
  isRetrying,
  onRetry,
}: OrganizationsSectionProps) {
  if (isPending) return <LoadingCards count={3} />;
  if (hasError)
    return (
      <ErrorState
        title="Couldn't load your organizations"
        description={
          isUnavailable
            ? 'The service may be temporarily unavailable. Try again in a moment.'
            : undefined
        }
        action={
          <Button variant="outline" onClick={onRetry} disabled={isRetrying}>
            {isRetrying ? 'Trying again…' : 'Try again'}
          </Button>
        }
      />
    );
  if (!organizations?.length) return <EmptyOrganizations />;
  return <OrganizationGrid organizations={organizations} />;
}
