'use client';

import { useQuery, useQueryClient } from '@tanstack/react-query';

import { POLL_INTERVAL_MS } from '@/constants';
import { usePageVisible } from '@/hooks';
import { useBecame } from '@/hooks/use-became';

import { publicKeys, publicOrganizationQueryOptions } from './public-queries';
import type { PublicOrganization } from './schemas';

function reportPending(organization: PublicOrganization | undefined) {
  const status = organization?.report?.status;
  return status === 'queued' || status === 'collecting';
}

export function usePublicOrganization(login: string) {
  const client = useQueryClient();
  const visible = usePageVisible();
  const query = useQuery({
    ...publicOrganizationQueryOptions(login),
    refetchInterval: ({ state }) =>
      visible && state.status !== 'error' && reportPending(state.data) ? POLL_INTERVAL_MS : false,
    refetchIntervalInBackground: false,
  });

  // The report data pages answered 404 until now; a finished run makes them worth asking again.
  useBecame(query.data?.report?.status === 'ready', () => {
    void client.invalidateQueries({ queryKey: publicKeys.lists() });
  });
  return query;
}
