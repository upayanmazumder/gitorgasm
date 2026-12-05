'use client';

import { isOrganizationMissing } from '@/api';
import {
  ErrorState,
  PageBody,
  PageHeader,
  PageSkeleton,
  PeriodSelect,
  usePeriod,
} from '@/components/common';
import { LinkButton } from '@/components/ui';
import { routes } from '@/lib/routes';
import { displayLogin } from '@/utils/text';

import { DataStatus, PeriodLabel } from '../analytics/display';
import { isReadDenied, ReadError } from '../feedback';
import { ContributorProfile } from './contributor-profile';
import { useContributor } from './data';

interface Props {
  login: string;
  userID: string;
}

export function ContributorView({ login, userID }: Props) {
  const [period] = usePeriod();
  const { profile, heatmap, validID } = useContributor(login, userID, period);
  const first = isReadDenied(profile.error) ? undefined : profile.data;

  return (
    <PageBody>
      <PageHeader
        title={first ? displayLogin(first.user_login, first.user_id) : 'Contributor'}
        description={isOrganizationMissing(profile.error) ? undefined : 'Contributor activity'}
        actions={
          <>
            <PeriodSelect />
            <LinkButton variant="outline" href={routes.org(login).analytics}>
              Back to analytics
            </LinkButton>
          </>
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
          {profile.isPending && <PageSkeleton height="h-40" />}
          {profile.isError && !first && (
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
