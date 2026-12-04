import { Button, Skeleton } from '@/components/ui';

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
  const pages = profile.data?.pages ?? [];
  const first = pages[0];
  if (!first) return null;
  const repositories = pages.flatMap(page => page.repositories.data);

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
      <ProfileRepositories
        repositories={repositories}
        collected={!!first.from}
        footer={
          profile.hasNextPage && (
            <Button
              variant="outline"
              size="sm"
              disabled={profile.isFetching}
              onClick={() => void profile.fetchNextPage()}
            >
              {profile.isFetchingNextPage ? 'Loading…' : 'Load more'}
            </Button>
          )
        }
      />
      {profile.isFetchNextPageError && (
        <ReadError
          error={profile.error}
          subject="more repositories"
          org={login}
          retrying={profile.isFetching}
          onRetry={() => void profile.fetchNextPage()}
        />
      )}
    </>
  );
}
