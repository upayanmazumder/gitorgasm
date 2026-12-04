import type { Metadata } from 'next';

import { ContributorView } from '@/components/organizations/contributors';

interface Props {
  params: Promise<{ login: string; userID: string }>;
}

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { login } = await params;
  return { title: `Contributor · ${login}` };
}

export default async function Page({ params }: Props) {
  const { login, userID } = await params;
  return <ContributorView login={login} userID={userID} />;
}
