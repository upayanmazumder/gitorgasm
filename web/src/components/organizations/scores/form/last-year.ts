import { parseInstant, toServerInstant } from '@/utils/time';

import type { ScoreFormValues } from './types';

const YEAR_MS = 365 * 24 * 60 * 60 * 1000;

// The year of data before the as-of instant, as a custom range the auto-apply can pick up.
export function lastYearForm(form: ScoreFormValues, asOf: string): ScoreFormValues | null {
  const end = parseInstant(asOf);
  if (!end) return null;
  const start = new Date(end.getTime() - YEAR_MS);
  return { ...form, period: 'custom', start: toServerInstant(start), end: toServerInstant(end) };
}
