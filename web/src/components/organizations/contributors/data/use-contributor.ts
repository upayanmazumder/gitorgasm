import { keepPreviousData, useQuery, type UseQueryResult } from '@tanstack/react-query';

import { DEFAULT_PERIOD, periodRange, usePageParams, type Period } from '@/components/common';

import { contributorQueryOptions, heatmapQueryOptions } from './contributor-query';
import { contributorIDSchema, type Contributor, type Heatmap } from './schemas';

export type ProfileQuery = UseQueryResult<Contributor>;
export type HeatmapQuery = UseQueryResult<Heatmap>;

interface ContributorQueries {
  profile: ProfileQuery;
  heatmap: HeatmapQuery;
  validID: boolean;
}

// The first read has no range, so the server's default window supplies the data_as_of that anchors every other period.
export function useContributor(login: string, userID: string, period: Period): ContributorQueries {
  const enabled = contributorIDSchema.safeParse(userID).success;
  const { page, perPage } = usePageParams();
  const paging = { page, perPage };
  const base = useQuery({
    ...contributorQueryOptions(login, userID, {}, paging),
    enabled,
    placeholderData: keepPreviousData,
  });
  const anchor = base.data?.state.data_as_of ?? null;
  const ranged = useQuery({
    ...contributorQueryOptions(login, userID, periodRange(period, anchor), paging),
    enabled: enabled && period !== DEFAULT_PERIOD && anchor !== null,
    placeholderData: keepPreviousData,
  });
  const profile = period === DEFAULT_PERIOD || anchor === null ? base : ranged;
  // The heatmap covers the same period as the profile, opening on its first day.
  const start = profile.data?.from ?? undefined;
  const heatmap = useQuery({
    ...heatmapQueryOptions(login, userID, start),
    enabled: enabled && profile.isSuccess,
    placeholderData: keepPreviousData,
  });
  return { profile, heatmap, validID: enabled };
}
