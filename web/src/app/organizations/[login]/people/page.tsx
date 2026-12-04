import type { Metadata } from 'next';

import { PeopleView } from '@/components/organizations/administration';

interface Props {
  params: Promise<{ login: string }>;
}

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { login } = await params;
  return { title: `People · ${login}` };
}

export default async function Page({ params }: Props) {
  const { login } = await params;
  return <PeopleView login={login} />;
}
