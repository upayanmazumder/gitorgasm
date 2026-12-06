import { routes } from '@/lib/routes';
import { formatCount } from '@/utils/number';
import { displayLogin, pluralize } from '@/utils/text';

import type { Overview } from '../data';

export function toTopContributorItems(login: string, overview: Overview, limit?: number) {
  return overview.top_contributors.slice(0, limit).map(contributor => ({
    key: String(contributor.user_id),
    label: displayLogin(contributor.user_login, contributor.user_id),
    value: contributor.event_count,
    href: routes.org(login).contributor(contributor.user_id),
  }));
}

export function eventsLabel(count: number) {
  return `${formatCount(count)} ${pluralize(count, 'contribution')}`;
}
