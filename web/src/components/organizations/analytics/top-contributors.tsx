import { BarList, SectionCard } from '@/components/common';
import { AFTER_FIRST_SYNC, NO_ACTIVITY_THIS_PERIOD } from '@/lib/copy';

import type { Overview } from './data';
import { eventsLabel, toTopContributorItems } from './model';

interface Props {
  login: string;
  overview: Overview;
}

export function TopContributors({ login, overview }: Props) {
  const items = toTopContributorItems(login, overview);

  return (
    <SectionCard title="Top contributors" description="Ranked by contributions in this period.">
      {items.length ? (
        <BarList items={items} valueLabel={eventsLabel} />
      ) : (
        <p className="text-muted-foreground">
          {overview.from ? NO_ACTIVITY_THIS_PERIOD : AFTER_FIRST_SYNC}
        </p>
      )}
    </SectionCard>
  );
}
