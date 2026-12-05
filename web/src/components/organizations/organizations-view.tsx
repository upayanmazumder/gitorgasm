import { PageBody, PageHeader } from '@/components/common';
import { LinkButton } from '@/components/ui';
import { routes } from '@/lib/routes';

import { OrganizationAuthorization } from './authorization';

export function OrganizationsView() {
  return (
    <PageBody>
      <PageHeader
        title="Organizations"
        description="Pick an organization to open its dashboard."
        actions={
          <LinkButton external href={routes.auth.install} variant="outline">
            Add organization
          </LinkButton>
        }
      />
      <OrganizationAuthorization />
    </PageBody>
  );
}
