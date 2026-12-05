import type { Metadata } from 'next';
import { dehydrate, HydrationBoundary } from '@tanstack/react-query';

import { serverClient } from '@/api/server';
import { DEFAULT_PER_PAGE } from '@/components/common';
import {
  publicOrganizationQueryOptions,
  publicScoresQueryOptions,
  PublicScoresView,
} from '@/components/organizations/public';
import { ScoresView } from '@/components/organizations/scores';
import { scoresQueryOptions } from '@/components/organizations/scores/data/scores-query';
import { getQueryClient } from '@/lib';
import { getOrgAccess } from '@/lib/org-access';

interface Props {
  params: Promise<{ login: string }>;
}

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { login } = await params;
  return { title: `Scores · ${login}` };
}

export default async function Page({ params }: Props) {
  const { login } = await params;
  const qc = getQueryClient();
  const client = await serverClient();
  if ((await getOrgAccess(login)).mode === 'public') {
    await Promise.all([
      qc.prefetchQuery(publicOrganizationQueryOptions(login, client)),
      qc.prefetchQuery(
        publicScoresQueryOptions(
          login,
          { view: 'contributors', page: 1, per_page: DEFAULT_PER_PAGE },
          client
        )
      ),
    ]);
    return (
      <HydrationBoundary state={dehydrate(qc)}>
        <PublicScoresView login={login} />
      </HydrationBoundary>
    );
  }
  await qc.prefetchQuery({
    ...scoresQueryOptions(
      login,
      { view: 'contributors', page: 1, per_page: DEFAULT_PER_PAGE, q: '' },
      client
    ),
    retry: false,
  });
  return (
    <HydrationBoundary state={dehydrate(qc)}>
      <ScoresView login={login} />
    </HydrationBoundary>
  );
}
