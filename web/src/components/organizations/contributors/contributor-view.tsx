'use client';

import { ErrorState, LoadingCards, PageBody, PageHeader } from '@/components/common';
import { LinkButton, Skeleton } from '@/components/ui';
import { routes } from '@/lib/routes';

import { DataStatus, PeriodLabel } from '../analytics/display';
import { isReadDenied, ReadError } from '../feedback';
import { ContributorProfile } from './contributor-profile';
import { useContributor } from './data';

interface Props {
  login: string;
  userID: string;
}

export function ContributorView({ login, userID }: Props) {
  const { profile, heatmap, validID } = useContributor(login, userID);
  const first = isReadDenied(profile.error) ? undefined : profile.data?.pages[0];

  return (
    <PageBody>
      <PageHeader
        title={first ? first.user_login || `User ${first.user_id}` : 'Contributor'}
        description="Contributor activity"
        actions={
          <LinkButton variant="outline" href={routes.org(login).analytics}>
            Back to analytics
          </LinkButton>
        }
        meta={first && <PeriodLabel from={first.from} to={first.to} />}
      />
      {!validID ? (
        <ErrorState
          pose="shrug"
          title="This contributor link isn't valid"
          description="Open a contributor from Analytics instead."
        />
      ) : (
        <>
          {profile.isPending && (
            <>
              <LoadingCards />
              <Skeleton className="h-40" />
            </>
          )}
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
              <ContributorProfile login={login} profile={profile} heatmap={heatmap} />
            </>
          )}
        </>
      )}
    </PageBody>
  );
}
