import type { Metadata } from 'next';

import { AnalyticsView } from '@/components/organizations/analytics';

interface Props {
  params: Promise<{ login: string }>;
}

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { login } = await params;
  return { title: `Analytics · ${login}` };
}

export default async function Page({ params }: Props) {
  const { login } = await params;
  return <AnalyticsView login={login} />;
}
