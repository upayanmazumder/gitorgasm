import { FolderGit2, FolderSearch, UserRound, Users } from 'lucide-react';

import { StatCard, StatGrid } from '@/components/common';
import { routes } from '@/lib/routes';
import { formatCount } from '@/utils/number';

import type { PublicOverview } from '../data';

function memberValue(overview: PublicOverview): string {
  if (overview.member_count === null) return 'Hidden';
  return `${formatCount(overview.member_count)}${overview.member_count_capped ? '+' : ''}`;
}

export function PublicOverviewStats({ overview }: { overview: PublicOverview }) {
  const org = routes.org(overview.login);
  return (
    <StatGrid>
      <StatCard
        label="Active contributors"
        value={overview.active_contributors}
        icon={Users}
        href={org.scores}
      />
      <StatCard
        label="Public repositories"
        value={overview.repository_count}
        icon={FolderGit2}
        href={org.repositories}
      />
      <StatCard
        label="Public members"
        value={memberValue(overview)}
        icon={UserRound}
        hint="Public members only"
      />
      {overview.repositories_scanned !== null && (
        <StatCard
          label="Repositories read in full"
          value={overview.repositories_scanned}
          icon={FolderSearch}
          hint={`out of ${formatCount(overview.repository_count)} public`}
        />
      )}
    </StatGrid>
  );
}
