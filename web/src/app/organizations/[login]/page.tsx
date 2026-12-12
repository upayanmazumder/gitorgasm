import type { Metadata } from 'next';
import { dehydrate, HydrationBoundary } from '@tanstack/react-query';

import { serverClient } from '@/api/server';
import { overviewQueryOptions } from '@/components/organizations/analytics';
import { OverviewView } from '@/components/organizations/overview';
import {
  publicOrganizationQueryOptions,
  publicOverviewQueryOptions,
  PublicOverviewView,
} from '@/components/organizations/public';
import { getOrgAccess } from '@/components/organizations/sync/org-access';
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
  const client = await serverClient();
  if ((await getOrgAccess(login)).mode === 'public') {
    await Promise.all([
      qc.prefetchQuery(publicOrganizationQueryOptions(login, client)),
      qc.prefetchQuery(publicOverviewQueryOptions(login, client)),
    ]);
    return (
      <HydrationBoundary state={dehydrate(qc)}>
        <PublicOverviewView login={login} />
      </HydrationBoundary>
    );
  }
  await qc.prefetchQuery({ ...overviewQueryOptions(login, {}, client), retry: false });
  return (
    <HydrationBoundary state={dehydrate(qc)}>
      <OverviewView login={login} />
    </HydrationBoundary>
  );
}
