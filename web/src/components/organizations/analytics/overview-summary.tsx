import { panelVariants } from '@/components/ui';

import type { Overview } from './data';
import { ActivityCounts, eventTotal, PeriodLabel } from './display';

interface Props {
  overview: Overview;
}

export function OverviewSummary({ overview }: Props) {
  const statistics = [
    ['Repositories', overview.repository_count],
    ['Members', overview.member_count],
    ['Teams', overview.team_count],
    ['Active contributors', overview.active_contributors],
  ] as const;

  return (
    <section
      aria-labelledby="overview-heading"
      className={panelVariants({ className: 'min-w-0 space-y-6' })}
    >
      <h2 id="overview-heading">Organization overview</h2>
      <dl className="grid grid-cols-2 gap-6 md:grid-cols-4">
        {statistics.map(([label, value]) => (
          <div key={label} className="min-w-0 space-y-1">
            <dt className="text-sm text-muted-foreground">{label}</dt>
            <dd className="font-semibold tabular-nums">{value}</dd>
          </div>
        ))}
      </dl>
      <PeriodLabel from={overview.from} to={overview.to} />
      {overview.from && overview.to && (
        <div className="space-y-4 border-t border-border pt-6">
          <h3>Recorded activity</h3>
          <p>
            <strong className="tabular-nums">{eventTotal(overview.counts)}</strong> recorded events
          </p>
          <ActivityCounts counts={overview.counts} />
          <p className="text-sm text-muted-foreground">
            Event counts include bots and zero-point activity; these are not weighted scores.
          </p>
        </div>
      )}
    </section>
  );
}
