import { afterAll, beforeAll, describe, expect, it } from 'vitest';

import { formatExact, formatInstantRange, formatRelative, formatTime } from '../format';

let previous: string | undefined;

beforeAll(() => {
  previous = process.env.TZ;
  process.env.TZ = 'Asia/Kolkata';
});

afterAll(() => {
  process.env.TZ = previous;
});

const at = (iso: string) => new Date(iso);

describe('formatRelative', () => {
  const instant = at('2026-12-04T09:00:00Z');

  it('counts minutes within the hour', () => {
    expect(formatRelative(instant, at('2026-12-04T09:30:00Z'))).toBe('30 min ago');
  });

  it('names the same local day with a 12-hour time', () => {
    expect(formatRelative(instant, at('2026-12-04T15:00:00Z'))).toBe('Today, 2:30 PM');
  });

  it('names the previous local day', () => {
    expect(formatRelative(instant, at('2026-12-05T10:00:00Z'))).toBe('Yesterday, 2:30 PM');
  });

  it('crosses local midnight, not UTC midnight, for tomorrow', () => {
    expect(formatRelative(at('2026-12-04T19:00:00Z'), at('2026-12-04T17:00:00Z'))).toBe(
      'Tomorrow, 12:30 AM'
    );
  });

  it('treats near instants as now in both directions', () => {
    expect(formatRelative(instant, at('2026-12-04T09:00:30Z'))).toBe('just now');
    expect(formatRelative(at('2026-12-04T09:00:30Z'), instant)).toBe('in a moment');
  });

  it('uses the full date beyond a week', () => {
    expect(formatRelative(instant, at('2026-12-20T09:00:00Z'))).toBe('Dec 4, 2:30 PM');
  });
});

describe('formatTime', () => {
  it('shows local noon on a 12-hour clock', () => {
    expect(formatTime(at('2026-12-04T06:30:00Z'))).toBe('12:00 PM');
  });
});

describe('formatExact', () => {
  it('includes the local offset', () => {
    expect(formatExact(at('2026-12-04T09:35:12Z'))).toContain('GMT+5:30');
  });
});

describe('formatInstantRange', () => {
  it('ends on the last included day', () => {
    expect(
      formatInstantRange(
        at('2026-11-04T00:00:00Z'),
        at('2026-12-04T00:00:00Z'),
        at('2026-12-10T00:00:00Z')
      )
    ).toBe('Nov 4 – Dec 4, 2026');
  });
});
