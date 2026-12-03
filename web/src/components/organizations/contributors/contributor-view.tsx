'use client';

import { PageHeader, PageShell } from '@/components/layout';
import { Button, LinkButton, StatusMessage } from '@/components/ui';

import { DataStatus } from '../analytics/display';
import { isReadDenied, ReadError } from '../feedback';
import { OrganizationNav } from '../navigation';
import { ActivityHeatmap } from './activity-heatmap';
import { useContributor } from './data';
import { ProfileRepositories } from './profile-repositories';
import { ProfileSummary } from './profile-summary';

interface Props {
  login: string;
  userID: string;
}

export function ContributorView({ login, userID }: Props) {
  const { profile, heatmap, validID } = useContributor(login, userID);
  const first = isReadDenied(profile.error) ? undefined : profile.data?.pages[0];
  const repositories = profile.data?.pages.flatMap(page => page.repositories.data) ?? [];
  return (
    <PageShell width="wide" className="min-w-0 wrap-anywhere">
      <div className="min-w-0 space-y-6">
        <PageHeader
          lead={
            <LinkButton
              href={`/organizations/${encodeURIComponent(login)}/analytics`}
              variant="link"
            >
              Analytics
            </LinkButton>
          }
          title={
            first
              ? `${first.user_login || `User ${first.user_id}`} activity`
              : 'Contributor activity'
          }
        />
        <OrganizationNav login={login} current="analytics" />
      </div>
      {!validID ? (
        <StatusMessage role="alert" tone="error">
          Contributor profiles require a positive, stable GitHub user ID.
        </StatusMessage>
      ) : (
        <>
          {profile.isPending && <StatusMessage role="status">Loading contributor…</StatusMessage>}
          {profile.isError && (!profile.isFetchNextPageError || !first) && (
            <ReadError
              error={profile.error}
              subject="contributor activity"
              org={login}
              retrying={profile.isFetching}
              onRetry={() => void profile.refetch()}
            />
          )}
          {first && (
            <>
              <DataStatus state={first.state} />
              <ProfileSummary profile={first} />
              <ProfileRepositories repositories={repositories} ingested={!!first.from} />
              {profile.isFetchNextPageError && (
                <ReadError
                  error={profile.error}
                  subject="contributor activity"
                  org={login}
                  retrying={profile.isFetching}
                  onRetry={() => void profile.fetchNextPage()}
                />
              )}
              {profile.hasNextPage && (
                <Button
                  variant="outline"
                  disabled={profile.isFetching}
                  onClick={() => void profile.fetchNextPage()}
                >
                  {profile.isFetchingNextPage ? 'Loading repositories…' : 'Load more repositories'}
                </Button>
              )}
              {heatmap.isPending && (
                <StatusMessage role="status">Loading daily activity…</StatusMessage>
              )}
              {heatmap.isError && (
                <ReadError
                  error={heatmap.error}
                  subject="contributor activity"
                  org={login}
                  retrying={heatmap.isFetching}
                  onRetry={() => void heatmap.refetch()}
                />
              )}
              {heatmap.data && !isReadDenied(heatmap.error) && (
                <ActivityHeatmap heatmap={heatmap.data} />
              )}
            </>
          )}
        </>
      )}
    </PageShell>
  );
}
