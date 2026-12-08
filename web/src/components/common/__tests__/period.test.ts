import { describe, expect, it } from 'vitest';

import { periodRange, smallestPeriodContaining } from '../period';

const asOf = '2026-12-01T00:00:00.000Z';

describe('periodRange', () => {
  it('anchors windows to data_as_of', () => {
    expect(periodRange('7d', asOf)).toEqual({ from: '2026-11-24T00:00:00.000Z', to: asOf });
    expect(periodRange('12m', asOf)).toEqual({ from: '2025-12-01T00:00:00.000Z', to: asOf });
  });

  it('omits from for all time and everything before the first sync', () => {
    // An omitted `from` would mean the preceding 30 days on the server.
    expect(periodRange('all', asOf)).toEqual({ from: '2008-01-01T00:00:00.000Z', to: asOf });
    expect(periodRange('90d', null)).toEqual({});
  });
});

describe('smallestPeriodContaining', () => {
  it('picks the narrowest preset that reaches the date', () => {
    expect(smallestPeriodContaining('2026-10-20T00:00:00Z', asOf)).toBe('90d');
    expect(smallestPeriodContaining('2026-11-30T00:00:00Z', asOf)).toBe('7d');
    expect(smallestPeriodContaining('2020-01-01T00:00:00Z', asOf)).toBe('all');
  });
});
