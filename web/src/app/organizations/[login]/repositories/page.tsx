import type { Metadata } from 'next';

import { RepositoriesView } from '@/components/organizations/repositories';

interface Props {
  params: Promise<{ login: string }>;
}

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { login } = await params;
  return { title: `Repositories · ${login}` };
}

export default async function Page({ params }: Props) {
  const { login } = await params;
  return <RepositoriesView login={login} />;
}
