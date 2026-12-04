import { afterAll, beforeAll, describe, expect, it } from 'vitest';

import { formatUtcDay, parseUtcDay } from '../utc-day';

let previous: string | undefined;

beforeAll(() => {
  previous = process.env.TZ;
  process.env.TZ = 'America/Los_Angeles';
});

afterAll(() => {
  process.env.TZ = previous;
});

describe('UTC days', () => {
  it('keeps the server calendar date in a zone behind UTC', () => {
    expect(formatUtcDay('2026-12-04')).toBe('Fri, Dec 4, 2026');
    expect(parseUtcDay('2026-12-04')?.toISOString()).toBe('2026-12-04T00:00:00.000Z');
  });
});
