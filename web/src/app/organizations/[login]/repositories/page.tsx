import type { Metadata } from 'next';
import { dehydrate, HydrationBoundary } from '@tanstack/react-query';

import { serverClient } from '@/api/server';
import { DEFAULT_PER_PAGE } from '@/components/common';
import {
  publicOrganizationQueryOptions,
  publicRepositoriesQueryOptions,
  PublicRepositoriesView,
} from '@/components/organizations/public';
import { RepositoriesView } from '@/components/organizations/repositories';
import { repositoriesQueryOptions } from '@/components/organizations/repositories/repositories-query';
import { getQueryClient } from '@/lib';
import { getOrgAccess } from '@/lib/org-access';

interface Props {
  params: Promise<{ login: string }>;
}

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { login } = await params;
  return { title: `Repositories · ${login}` };
}

export default async function Page({ params }: Props) {
  const { login } = await params;
  const qc = getQueryClient();
  const client = await serverClient();
  const firstPage = { page: 1, per_page: DEFAULT_PER_PAGE } as const;
  if ((await getOrgAccess(login)).mode === 'public') {
    await Promise.all([
      qc.prefetchQuery(publicOrganizationQueryOptions(login, client)),
      qc.prefetchQuery(publicRepositoriesQueryOptions(login, firstPage, client)),
    ]);
    return (
      <HydrationBoundary state={dehydrate(qc)}>
        <PublicRepositoriesView login={login} />
      </HydrationBoundary>
    );
  }
  await qc.prefetchQuery({ ...repositoriesQueryOptions(login, firstPage, client), retry: false });
  return (
    <HydrationBoundary state={dehydrate(qc)}>
      <RepositoriesView login={login} />
    </HydrationBoundary>
  );
}
