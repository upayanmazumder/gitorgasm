import { parseAsStringLiteral, useQueryState } from 'nuqs';

const TABS = ['members', 'requests', 'audit'] as const;

export type PeopleTab = (typeof TABS)[number];

const tabParser = parseAsStringLiteral(TABS)
  .withDefault('members')
  .withOptions({ history: 'replace' });

export function usePeopleTab() {
  return useQueryState('tab', tabParser);
}
