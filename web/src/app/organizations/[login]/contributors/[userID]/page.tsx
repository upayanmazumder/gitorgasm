import { ContributorView } from '@/components/organizations/contributors';

export default async function ContributorPage({
  params,
}: {
  params: Promise<{ login: string; userID: string }>;
}) {
  const { login, userID } = await params;
  return <ContributorView login={login} userID={userID} />;
}
