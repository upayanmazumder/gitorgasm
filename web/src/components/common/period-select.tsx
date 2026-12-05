'use client';

import { parseAsInteger, parseAsStringLiteral, useQueryStates } from 'nuqs';

import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui';

import { DEFAULT_PERIOD, PERIOD_OPTIONS, PERIOD_VALUES, type Period } from './period';

export function usePeriod() {
  const [params, setParams] = useQueryStates(
    {
      period: parseAsStringLiteral(PERIOD_VALUES).withDefault(DEFAULT_PERIOD),
      page: parseAsInteger,
    },
    { history: 'replace' }
  );
  // A new window changes the row count, so the old page may not exist.
  const setPeriod = (period: Period) => setParams({ period, page: null });
  return [params.period, setPeriod] as const;
}

export function PeriodSelect() {
  const [period, setPeriod] = usePeriod();

  return (
    <Select
      value={period}
      onValueChange={next => {
        const parsed = PERIOD_OPTIONS.find(option => option.value === next);
        if (parsed) setPeriod(parsed.value);
      }}
    >
      <SelectTrigger size="sm" aria-label="Period">
        <SelectValue>{PERIOD_OPTIONS.find(option => option.value === period)?.label}</SelectValue>
      </SelectTrigger>
      <SelectContent>
        {PERIOD_OPTIONS.map(option => (
          <SelectItem key={option.value} value={option.value}>
            {option.label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}
