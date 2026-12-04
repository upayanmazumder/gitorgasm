import type { Metadata } from 'next';

import { OverviewView } from '@/components/organizations/overview';

interface Props {
  params: Promise<{ login: string }>;
}

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { login } = await params;
  return { title: `Overview · ${login}` };
}

export default async function Page({ params }: Props) {
  const { login } = await params;
  return <OverviewView login={login} />;
}
