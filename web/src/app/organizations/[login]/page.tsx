import type { Metadata } from 'next';
import { dehydrate, HydrationBoundary } from '@tanstack/react-query';

import { serverClient } from '@/api/server';
import { overviewQueryOptions } from '@/components/organizations/analytics/data/overview-query';
import { OverviewView } from '@/components/organizations/overview';
import { getQueryClient } from '@/lib';

interface Props {
  params: Promise<{ login: string }>;
}

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { login } = await params;
  return { title: `Overview · ${login}` };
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
      <OverviewView login={login} />
    </HydrationBoundary>
  );
}
