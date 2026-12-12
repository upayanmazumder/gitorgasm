import { BarList, KeyValueList, SectionCard } from '@/components/common';
import { LinkButton } from '@/components/ui';
import { NO_ACTIVITY_THIS_PERIOD } from '@/lib/copy';
import { routes } from '@/lib/routes';
import { formatCount } from '@/utils/number';
import { displayLogin } from '@/utils/text';

import { eventsLabel } from '../../analytics';
import type { PublicOverview } from '../data';

const COUNT_LABELS: [keyof PublicOverview['counts'], string][] = [
  ['commit', 'Commits'],
  ['pr_open', 'Pull requests opened'],
  ['pr_merge', 'Pull requests merged'],
  ['review', 'Reviews'],
  ['review_comment', 'Review comments'],
  ['comment', 'Comments'],
  ['issue_open', 'Issues opened'],
  ['issue_close', 'Issues closed'],
];

export function PublicOverviewActivity({ overview }: { overview: PublicOverview }) {
  const top = overview.top_contributors.map(contributor => ({
    key: String(contributor.user_id),
    label: displayLogin(contributor.user_login, contributor.user_id),
    value: contributor.event_count,
  }));

  return (
    <div className="grid gap-6 lg:grid-cols-2">
      <SectionCard
        title="Top contributors"
        className="min-w-0"
        footer={
          <LinkButton variant="outline" size="sm" href={routes.org(overview.login).scores}>
            See all scores
          </LinkButton>
        }
      >
        {top.length ? (
          <BarList items={top} valueLabel={eventsLabel} />
        ) : (
          <p className="text-sm text-muted-foreground">{NO_ACTIVITY_THIS_PERIOD}</p>
        )}
      </SectionCard>
      <SectionCard title="Activity" className="min-w-0">
        <KeyValueList
          columns={2}
          items={COUNT_LABELS.map(([key, label]) => ({
            label,
            value: formatCount(overview.counts[key]),
          }))}
        />
      </SectionCard>
    </div>
  );
}
