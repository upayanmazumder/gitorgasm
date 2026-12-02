import { RepositoriesView } from '@/components/organizations/repositories';

export default async function OrganizationRepositoriesPage({
  params,
}: {
  params: Promise<{ login: string }>;
}) {
  const { login } = await params;
  return <RepositoriesView login={login} />;
}
