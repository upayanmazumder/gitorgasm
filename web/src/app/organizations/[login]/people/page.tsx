import type { Metadata } from 'next';
import { dehydrate, HydrationBoundary } from '@tanstack/react-query';

import { serverClient } from '@/api/server';
import { DEFAULT_PER_PAGE } from '@/components/common';
import { PeopleView } from '@/components/organizations/administration';
import { membersQueryOptions } from '@/components/organizations/administration/data/use-member-directory';
import { getQueryClient } from '@/lib';

interface Props {
  params: Promise<{ login: string }>;
}

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { login } = await params;
  return { title: `People · ${login}` };
}

export default async function Page({ params }: Props) {
  const { login } = await params;
  const qc = getQueryClient();
  await qc.prefetchQuery(
    membersQueryOptions(
      login,
      { role: 'all', page: 1, per_page: DEFAULT_PER_PAGE },
      await serverClient()
    )
  );
  return (
    <HydrationBoundary state={dehydrate(qc)}>
      <PeopleView login={login} />
    </HydrationBoundary>
  );
}
