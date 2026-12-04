import { BarList, SectionCard } from '@/components/common';
import { routes } from '@/lib/routes';
import { formatCount } from '@/utils/number';

import type { Overview } from './data';

interface Props {
  login: string;
  overview: Overview;
}

export function TopContributors({ login, overview }: Props) {
  const org = routes.org(login);
  const items = overview.top_contributors.map(contributor => ({
    key: String(contributor.user_id),
    label: contributor.user_login || `User ${contributor.user_id}`,
    value: contributor.event_count,
    href: org.contributor(contributor.user_id),
  }));

  return (
    <SectionCard title="Top contributors" description="Ranked by events in this period.">
      {items.length ? (
        <BarList
          items={items}
          valueLabel={value => `${formatCount(value)} ${value === 1 ? 'event' : 'events'}`}
        />
      ) : (
        <p className="text-muted-foreground">
          {overview.from
            ? 'No activity in this period.'
            : 'Contributors show up after the first sync.'}
        </p>
      )}
    </SectionCard>
  );
}
