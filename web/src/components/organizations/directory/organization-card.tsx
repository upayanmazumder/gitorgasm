import { ArrowRight } from 'lucide-react';

import { CardLink, UserAvatar } from '@/components/common';
import { Card, CardContent } from '@/components/ui';
import { routes } from '@/lib/routes';
import { formatCount } from '@/utils/number';

import type { Organization } from '../model';
import { SyncState } from './sync-state';

interface Props {
  organization: Organization;
}

// The link stretches over the card so the timestamp tooltip stays its own focus stop.
export function OrganizationCard({ organization }: Props) {
  const { login, github_id: githubId, repository_count: count } = organization;

  return (
    <Card interactive className="h-full">
      <CardContent className="flex items-start gap-3">
        <UserAvatar login={login} githubId={githubId} />
        <div className="min-w-0 flex-1 space-y-2">
          <CardLink
            href={routes.org(login).overview}
            className="block truncate text-base font-semibold"
          >
            {login}
          </CardLink>
          <p className="text-muted-foreground tabular">
            {formatCount(count)} {count === 1 ? 'repository' : 'repositories'}
          </p>
          <SyncState organization={organization} />
        </div>
        <ArrowRight aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
      </CardContent>
    </Card>
  );
}
