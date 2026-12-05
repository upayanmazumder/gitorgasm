import type { Metadata } from 'next';
import { dehydrate, HydrationBoundary } from '@tanstack/react-query';

import { serverClient } from '@/api/server';
import { DEFAULT_PER_PAGE } from '@/components/common';
import { ContributorView } from '@/components/organizations/contributors';
import { contributorQueryOptions } from '@/components/organizations/contributors/data/contributor-query';
import { PublicSectionLocked } from '@/components/organizations/public';
import { getQueryClient } from '@/lib';
import { getOrgAccess } from '@/lib/org-access';

interface Props {
  params: Promise<{ login: string; userID: string }>;
}

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { login } = await params;
  return { title: `Contributor · ${login}` };
}

export default async function Page({ params }: Props) {
  const { login, userID } = await params;
  if ((await getOrgAccess(login)).mode === 'public') {
    return <PublicSectionLocked section="Contributor profile" />;
  }
  const qc = getQueryClient();
  await qc.prefetchQuery({
    ...contributorQueryOptions(
      login,
      userID,
      {},
      { page: 1, perPage: DEFAULT_PER_PAGE },
      await serverClient()
    ),
    retry: false,
  });
  return (
    <HydrationBoundary state={dehydrate(qc)}>
      <ContributorView login={login} userID={userID} />
    </HydrationBoundary>
  );
}
