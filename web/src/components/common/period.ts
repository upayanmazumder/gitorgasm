export const PERIOD_OPTIONS = [
  { value: '7d', label: '7 days', days: 7 },
  { value: '30d', label: '30 days', days: 30 },
  { value: '90d', label: '90 days', days: 90 },
  { value: '12m', label: '12 months', days: 365 },
  { value: 'all', label: 'All time', days: null },
] as const;

export type Period = (typeof PERIOD_OPTIONS)[number]['value'];

export const PERIOD_VALUES = PERIOD_OPTIONS.map(option => option.value);
export const DEFAULT_PERIOD: Period = '30d';

export interface PeriodRange {
  from?: string;
  to?: string;
}

export function periodOption(period: Period) {
  return PERIOD_OPTIONS.find(option => option.value === period) ?? PERIOD_OPTIONS[1];
}

// The analytics API reads an omitted `from` as the preceding 30 days, so all time needs an explicit
// start. It matches the server's history floor, which predates GitHub: nothing is collected before it.
export const ALL_TIME_START = '2008-01-01T00:00:00.000Z';

// Ranges anchor to the data's own clock so a stale sync never shows an empty trailing window.
export function periodRange(period: Period, dataAsOf: string | null): PeriodRange {
  if (!dataAsOf) return {};
  const to = new Date(dataAsOf);
  if (Number.isNaN(to.getTime())) return {};
  const end = to.toISOString();
  if (period === 'all') return { from: ALL_TIME_START, to: end };
  const from = new Date(to);
  if (period === '12m') from.setUTCFullYear(from.getUTCFullYear() - 1);
  else from.setUTCDate(from.getUTCDate() - periodOption(period).days!);
  return { from: from.toISOString(), to: end };
}

export function smallestPeriodContaining(lastActivityAt: string, dataAsOf: string | null): Period {
  const last = Date.parse(lastActivityAt);
  const preset = PERIOD_OPTIONS.find(option => {
    const from = periodRange(option.value, dataAsOf).from;
    return option.value !== 'all' && from !== undefined && last >= Date.parse(from);
  });
  return preset?.value ?? 'all';
}
