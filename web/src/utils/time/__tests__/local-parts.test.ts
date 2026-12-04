import { afterAll, beforeAll, describe, expect, it } from 'vitest';

import { combineLocal, toLocalTime } from '../local-parts';
import { toServerInstant } from '../parse';

let previous: string | undefined;

beforeAll(() => {
  previous = process.env.TZ;
  process.env.TZ = 'Asia/Kolkata';
});

afterAll(() => {
  process.env.TZ = previous;
});

describe('combineLocal', () => {
  const day = new Date(2026, 0, 1);

  it('maps 12 AM to local midnight', () => {
    const date = combineLocal(day, { hour12: 12, minute: 0, meridiem: 'AM' });
    expect(toServerInstant(date)).toBe('2025-12-31T18:30:00.000Z');
  });

  it('maps 12 PM to local noon', () => {
    const date = combineLocal(day, { hour12: 12, minute: 0, meridiem: 'PM' });
    expect(toServerInstant(date)).toBe('2026-01-01T06:30:00.000Z');
  });

  it('round-trips through toLocalTime', () => {
    const time = { hour12: 5, minute: 45, meridiem: 'PM' } as const;
    expect(toLocalTime(combineLocal(day, time))).toEqual(time);
  });
});
