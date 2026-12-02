import Link from 'next/link';

import { panelVariants } from '@/components/ui';

import type { Overview } from './data';

interface Props {
  login: string;
  overview: Overview;
}

export function TopContributors({ login, overview }: Props) {
  return (
    <section
      aria-labelledby="top-contributors-heading"
      className={panelVariants({ className: 'min-w-0 space-y-4' })}
    >
      <h2 id="top-contributors-heading">Top contributors</h2>
      <p className="text-sm text-muted-foreground">
        Ranked by recorded events in the overview period.
      </p>
      {overview.top_contributors.length ? (
        <ol className="divide-y divide-border">
          {overview.top_contributors.map(contributor => (
            <li
              key={contributor.user_id}
              className="flex flex-wrap items-baseline justify-between gap-3 py-3"
            >
              <Link
                className="min-w-0 wrap-anywhere underline underline-offset-4"
                href={`/organizations/${encodeURIComponent(login)}/contributors/${contributor.user_id}`}
              >
                {contributor.user_login || `User ${contributor.user_id}`}
              </Link>
              <span className="tabular-nums">{contributor.event_count} events</span>
            </li>
          ))}
        </ol>
      ) : (
        <p className="text-muted-foreground">
          {overview.from
            ? 'No recorded activity in this period.'
            : 'Contributors will appear after activity is ingested.'}
        </p>
      )}
    </section>
  );
}
