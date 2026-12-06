import { Activity, GitCommitHorizontal, GitMerge, MessageSquareCode } from 'lucide-react';

import { StatCard, StatGrid } from '@/components/common';
import { formatCount } from '@/utils/number';

import { eventTotal } from '../analytics';
import type { Contributor } from './data';

export function ContributorStats({ profile }: { profile: Contributor }) {
  const lines = `+${formatCount(profile.additions)} / −${formatCount(profile.deletions)} lines`;
  return (
    <StatGrid>
      <StatCard
        label="Contributions"
        value={eventTotal(profile.counts)}
        icon={Activity}
        hint={lines}
      />
      <StatCard label="Commits" value={profile.counts.commit} icon={GitCommitHorizontal} />
      <StatCard label="Pull requests merged" value={profile.counts.pr_merge} icon={GitMerge} />
      <StatCard label="Reviews" value={profile.counts.review} icon={MessageSquareCode} />
    </StatGrid>
  );
}
