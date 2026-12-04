import type { Organization } from '../model';
import { OrganizationCard } from './organization-card';

interface Props {
  organizations: readonly Organization[];
}

export function OrganizationGrid({ organizations }: Props) {
  return (
    <ul aria-label="Your organizations" className="grid gap-4 md:grid-cols-2 lg:grid-cols-3">
      {organizations.map(organization => (
        <li key={organization.login}>
          <OrganizationCard organization={organization} />
        </li>
      ))}
    </ul>
  );
}
