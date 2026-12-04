import { FolderGit2, UserRound, Users, UsersRound } from 'lucide-react';

import { StatCard, StatGrid } from '@/components/common';
import { routes } from '@/lib/routes';

import type { Overview } from '../analytics';

interface Props {
  login: string;
  overview: Overview;
}

export function OverviewStats({ login, overview }: Props) {
  const org = routes.org(login);
  return (
    <StatGrid>
      <StatCard
        label="Active contributors"
        value={overview.active_contributors}
        icon={Users}
        href={org.analytics}
      />
      <StatCard label="Members" value={overview.member_count} icon={UserRound} href={org.people} />
      <StatCard
        label="Repositories"
        value={overview.repository_count}
        icon={FolderGit2}
        href={org.repositories}
      />
      <StatCard label="Teams" value={overview.team_count} icon={UsersRound} href={org.people} />
    </StatGrid>
  );
}
