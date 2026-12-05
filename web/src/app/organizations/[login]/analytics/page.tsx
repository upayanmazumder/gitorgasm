import type { Metadata } from 'next';
import { dehydrate, HydrationBoundary } from '@tanstack/react-query';

import { serverClient } from '@/api/server';
import { AnalyticsView } from '@/components/organizations/analytics';
import { overviewQueryOptions } from '@/components/organizations/analytics/data/overview-query';
import { getQueryClient } from '@/lib';

interface Props {
  params: Promise<{ login: string }>;
}

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { login } = await params;
  return { title: `Analytics · ${login}` };
}

export default async function Page({ params }: Props) {
  const { login } = await params;
  const qc = getQueryClient();
  await qc.prefetchQuery({
    ...overviewQueryOptions(login, {}, await serverClient()),
    retry: false,
  });
  return (
    <HydrationBoundary state={dehydrate(qc)}>
      <AnalyticsView login={login} />
    </HydrationBoundary>
  );
}
