import { parseAsInteger, parseAsString, parseAsStringLiteral, useQueryStates } from 'nuqs';

const TABS = ['members', 'requests', 'audit'] as const;

export type PeopleTab = (typeof TABS)[number];

const parsers = {
  tab: parseAsStringLiteral(TABS).withDefault('members'),
  page: parseAsInteger,
  q: parseAsString,
};

export function usePeopleTab() {
  const [params, setParams] = useQueryStates(parsers, { history: 'replace' });
  // A page number or search from one tab means nothing on the next.
  const setTab = (tab: PeopleTab) => setParams({ tab, page: null, q: null });
  return [params.tab, setTab] as const;
}
