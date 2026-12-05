import { EmptyState } from '@/components/common';
import { LinkButton } from '@/components/ui';
import { routes } from '@/lib/routes';

export function EmptyOrganizations() {
  return (
    <EmptyState
      pose="search"
      title="No organizations yet"
      description="Install the GitHub App on an organization to see it here."
      action={
        <LinkButton external href={routes.auth.install}>
          Install GitHub App
        </LinkButton>
      }
    />
  );
}
