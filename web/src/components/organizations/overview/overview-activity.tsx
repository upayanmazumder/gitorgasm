import { BarList, SectionCard } from '@/components/common';
import { LinkButton } from '@/components/ui';
import { routes } from '@/lib/routes';
import { formatCount } from '@/utils/number';

import { ActivityChart, type Overview } from '../analytics';

interface Props {
  login: string;
  overview: Overview;
}

export function OverviewActivity({ login, overview }: Props) {
  const org = routes.org(login);
  const top = overview.top_contributors.slice(0, 5).map(contributor => ({
    key: String(contributor.user_id),
    label: contributor.user_login || `User ${contributor.user_id}`,
    value: contributor.event_count,
    href: org.contributor(contributor.user_id),
  }));

  return (
    <div className="grid gap-6 lg:grid-cols-3">
      <SectionCard
        title="Activity"
        className="min-w-0 lg:col-span-2"
        footer={
          <LinkButton variant="outline" size="sm" href={org.analytics}>
            Open analytics
          </LinkButton>
        }
      >
        <ActivityChart counts={overview.counts} />
      </SectionCard>
      <SectionCard
        title="Top contributors"
        className="min-w-0"
        footer={
          <LinkButton variant="outline" size="sm" href={org.scores}>
            See all scores
          </LinkButton>
        }
      >
        {top.length ? (
          <BarList items={top} valueLabel={value => `${formatCount(value)} events`} />
        ) : (
          <p className="text-sm text-muted-foreground">No activity in this period.</p>
        )}
      </SectionCard>
    </div>
  );
}
