import { GitCommitHorizontal, GitMerge, MessageSquareCode, Users } from 'lucide-react';

import { StatCard, StatGrid } from '@/components/common';

import type { Overview } from './data';

export function AnalyticsStats({ overview }: { overview: Overview }) {
  return (
    <StatGrid>
      <StatCard label="Active contributors" value={overview.active_contributors} icon={Users} />
      <StatCard label="Commits" value={overview.counts.commit} icon={GitCommitHorizontal} />
      <StatCard label="Pull requests merged" value={overview.counts.pr_merge} icon={GitMerge} />
      <StatCard label="Reviews" value={overview.counts.review} icon={MessageSquareCode} />
    </StatGrid>
  );
}
