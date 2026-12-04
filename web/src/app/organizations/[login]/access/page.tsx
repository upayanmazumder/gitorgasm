import type { Metadata } from 'next';

import { AccessView } from '@/components/organizations/access';

interface Props {
  params: Promise<{ login: string }>;
}

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { login } = await params;
  return { title: `Access · ${login}` };
}

export default async function Page({ params }: Props) {
  const { login } = await params;
  return <AccessView login={login} />;
}
