import { dehydrate, HydrationBoundary } from '@tanstack/react-query';

import { serverClient } from '@/api/server';
import { syncStatusQueryOptions } from '@/components/organizations/sync/sync-query';
import { getQueryClient } from '@/lib';

interface Props {
  children: React.ReactNode;
  params: Promise<{ login: string }>;
}

// The shell and the page both read sync status; seeding it keeps the first client render equal to the server's.
export default async function Layout({ children, params }: Props) {
  const { login } = await params;
  const qc = getQueryClient();
  await qc.prefetchQuery(syncStatusQueryOptions(login, await serverClient()));
  return <HydrationBoundary state={dehydrate(qc)}>{children}</HydrationBoundary>;
}
