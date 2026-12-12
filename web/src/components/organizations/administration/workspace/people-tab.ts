import { parseAsInteger, parseAsString, parseAsStringLiteral, useQueryStates } from 'nuqs';

import type { PeopleTab } from './types';

export const TABS = ['members', 'requests', 'audit'] as const;

const parsers = {
  tab: parseAsStringLiteral(TABS).withDefault('members'),
  page: parseAsInteger,
  q: parseAsString,
  per_page: parseAsInteger,
  sort: parseAsString,
  order: parseAsString,
  role: parseAsString,
  action: parseAsString,
};

export function usePeopleTab() {
  const [params, setParams] = useQueryStates(parsers, { history: 'replace' });
  // Paging, search, sort, and filters from one tab mean nothing on the next.
  const setTab = (tab: PeopleTab) =>
    setParams({
      tab,
      page: null,
      q: null,
      per_page: null,
      sort: null,
      order: null,
      role: null,
      action: null,
    });
  return [params.tab, setTab] as const;
}
