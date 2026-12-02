import { AccessView } from '@/components/organizations/access';

export default async function OrganizationAccessPage({
  params,
}: {
  params: Promise<{ login: string }>;
}) {
  const { login } = await params;
  return <AccessView login={login} />;
}
