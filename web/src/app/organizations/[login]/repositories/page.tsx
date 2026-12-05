import type { Metadata } from 'next';
import { dehydrate, HydrationBoundary } from '@tanstack/react-query';

import { serverClient } from '@/api/server';
import { DEFAULT_PER_PAGE } from '@/components/common';
import { RepositoriesView } from '@/components/organizations/repositories';
import { repositoriesQueryOptions } from '@/components/organizations/repositories/repositories-query';
import { getQueryClient } from '@/lib';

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
  await qc.prefetchQuery({
    ...repositoriesQueryOptions(
      login,
      { page: 1, per_page: DEFAULT_PER_PAGE },
      await serverClient()
    ),
    retry: false,
  });
  return (
    <HydrationBoundary state={dehydrate(qc)}>
      <RepositoriesView login={login} />
    </HydrationBoundary>
  );
}
