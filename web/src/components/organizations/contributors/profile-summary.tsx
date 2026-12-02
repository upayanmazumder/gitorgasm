import { panelVariants } from '@/components/ui';

import { ActivityCounts, eventTotal, PeriodLabel } from '../analytics/display';
import type { Contributor } from './data';

interface Props {
  profile: Contributor;
}

export function ProfileSummary({ profile }: Props) {
  return (
    <section
      aria-labelledby="profile-totals-heading"
      className={panelVariants({ className: 'min-w-0 space-y-6' })}
    >
      <h2 id="profile-totals-heading">Contributor totals</h2>
      <p className="text-sm wrap-anywhere text-muted-foreground">
        {profile.user_login || `User ${profile.user_id}`} · GitHub user ID {profile.user_id}
      </p>
      <PeriodLabel from={profile.from} to={profile.to} />
      {profile.from && profile.to ? (
        <>
          <dl className="grid gap-4 md:grid-cols-3">
            <div>
              <dt>Recorded events</dt>
              <dd className="font-semibold tabular-nums">{eventTotal(profile.counts)}</dd>
            </div>
            <div>
              <dt>Lines added</dt>
              <dd className="font-semibold tabular-nums">{profile.additions}</dd>
            </div>
            <div>
              <dt>Lines deleted</dt>
              <dd className="font-semibold tabular-nums">{profile.deletions}</dd>
            </div>
          </dl>
          <ActivityCounts counts={profile.counts} />
          {!eventTotal(profile.counts) && (
            <p className="text-muted-foreground">No recorded activity in this period.</p>
          )}
          <p className="text-sm text-muted-foreground">
            Counts include all recorded events, including bots and zero-point activity. Line totals
            use recorded event metadata.
          </p>
        </>
      ) : (
        <p className="text-muted-foreground">Totals will appear after activity is ingested.</p>
      )}
    </section>
  );
}
