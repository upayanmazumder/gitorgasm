import { EmptyState } from '@/components/common';

export function OverviewEmpty({ login }: { login: string }) {
  return (
    <EmptyState
      pose="sleep"
      title="Nothing to show yet"
      description={`We're collecting activity for ${login}. This page fills in after the first sync.`}
      compact
    />
  );
}
