import type { PERIOD_OPTIONS } from './period';

export type Period = (typeof PERIOD_OPTIONS)[number]['value'];

export interface PeriodRange {
  from?: string;
  to?: string;
}

export type StatusTone = 'neutral' | 'info' | 'success' | 'warning' | 'error' | 'working';
