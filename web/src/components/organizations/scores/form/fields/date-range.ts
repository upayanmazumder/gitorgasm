import type { DateRange } from 'react-day-picker';

import {
  combineLocal,
  isLocalMidnight,
  nextLocalDay,
  parseInstant,
  startOfLocalDay,
  toLocalTime,
  toServerInstant,
  type LocalTime,
} from '@/utils/time';

export const DEFAULT_START: LocalTime = { hour12: 9, minute: 0, meridiem: 'AM' };
export const DEFAULT_END: LocalTime = { hour12: 5, minute: 0, meridiem: 'PM' };

export interface RangeValue {
  range: DateRange | undefined;
  startTime: LocalTime;
  endTime: LocalTime;
}

export function hasTimes(start: string, end: string): boolean {
  return [start, end].some(value => {
    const date = parseInstant(value);
    return date !== null && !isLocalMidnight(date);
  });
}

// Without times the end instant is exclusive (next local midnight), so the picked day is the one before it.
export function toRangeValue(start: string, end: string, timed: boolean): RangeValue {
  const from = parseInstant(start);
  const until = parseInstant(end);
  const to = until && startOfLocalDay(timed ? until : new Date(until.getTime() - 1));
  return {
    range: from ? { from: startOfLocalDay(from), to: to ?? undefined } : undefined,
    startTime: timed && from ? toLocalTime(from) : DEFAULT_START,
    endTime: timed && until ? toLocalTime(until) : DEFAULT_END,
  };
}

export function toInstants(value: RangeValue, timed: boolean): [string, string] {
  const { range, startTime, endTime } = value;
  if (!range?.from) return ['', ''];
  const start = timed ? combineLocal(range.from, startTime) : startOfLocalDay(range.from);
  if (!range.to) return [toServerInstant(start), ''];
  const end = timed ? combineLocal(range.to, endTime) : nextLocalDay(range.to);
  return [toServerInstant(start), toServerInstant(end)];
}
