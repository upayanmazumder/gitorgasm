import { Skeleton } from '@/components/ui';

import { isReadDenied, ReadError } from '../feedback';
import { ActivityHeatmap } from './activity-heatmap';
import { ContributorStats } from './contributor-stats';
import type { HeatmapQuery, ProfileQuery } from './data';
import { ProfileRepositories } from './profile-repositories';

interface Props {
  login: string;
  profile: ProfileQuery;
  heatmap: HeatmapQuery;
}

export function ContributorProfile({ login, profile, heatmap }: Props) {
  const first = profile.data;
  if (!first) return null;

  return (
    <>
      <ContributorStats profile={first} />
      {heatmap.isPending && <Skeleton className="h-48" />}
      {heatmap.isError && (
        <ReadError
          error={heatmap.error}
          subject="daily activity"
          org={login}
          retrying={heatmap.isFetching}
          onRetry={() => void heatmap.refetch()}
        />
      )}
      {heatmap.data && !isReadDenied(heatmap.error) && <ActivityHeatmap heatmap={heatmap.data} />}
      <ProfileRepositories repositories={first.repositories} collected={!!first.from} />
    </>
  );
}
