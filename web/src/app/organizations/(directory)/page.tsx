import type { Metadata } from 'next';

import { OrganizationsView } from '@/components/organizations';

export const metadata: Metadata = { title: 'Organizations' };

export default function OrganizationsPage() {
  return <OrganizationsView />;
}
