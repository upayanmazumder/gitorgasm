import {
  useInfiniteQuery,
  useQuery,
  type InfiniteData,
  type UseInfiniteQueryResult,
  type UseQueryResult,
} from '@tanstack/react-query';

import { request } from '@/api';
import { createQueryKeys } from '@/lib';

import {
  contributorIDSchema,
  contributorSchema,
  heatmapSchema,
  type Contributor,
  type Heatmap,
} from './schemas';

const contributorKeys = createQueryKeys('contributor');
const heatmapKeys = createQueryKeys('contributor-heatmap');

interface PageParam {
  cursor: string | null;
  from?: string;
  to?: string;
}

export type ProfileQuery = UseInfiniteQueryResult<InfiniteData<Contributor>>;
export type HeatmapQuery = UseQueryResult<Heatmap>;

interface ContributorQueries {
  profile: ProfileQuery;
  heatmap: HeatmapQuery;
  validID: boolean;
}

export function useContributor(login: string, userID: string): ContributorQueries {
  const enabled = contributorIDSchema.safeParse(userID).success;
  const url = `/v1/organizations/${encodeURIComponent(login)}/contributors/${encodeURIComponent(userID)}`;
  const profile = useInfiniteQuery({
    queryKey: contributorKeys.detail(url),
    queryFn: ({ signal, pageParam }) =>
      request({
        url,
        signal,
        schema: contributorSchema,
        params: { ...pageParam, cursor: pageParam.cursor ?? undefined, limit: 20 },
      }),
    initialPageParam: { cursor: null } as PageParam,
    getNextPageParam: (last): PageParam | undefined =>
      last.repositories.next_cursor
        ? {
            cursor: last.repositories.next_cursor,
            from: last.from ?? undefined,
            to: last.to ?? undefined,
          }
        : undefined,
    enabled,
    retry: false,
  });
  const heatmap = useQuery({
    queryKey: heatmapKeys.detail(url),
    queryFn: ({ signal }) => request({ url: `${url}/heatmap`, signal, schema: heatmapSchema }),
    enabled,
    retry: false,
  });
  return { profile, heatmap, validID: enabled };
}
