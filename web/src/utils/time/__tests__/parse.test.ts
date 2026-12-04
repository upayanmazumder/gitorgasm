import { describe, expect, it } from 'vitest';

import { normalizeInstant, parseInstant, toServerInstant } from '../parse';

describe('parseInstant', () => {
  it('converts an offset instant to UTC on the wire', () => {
    const date = parseInstant('2026-10-26T08:00:00+05:30');
    expect(date && toServerInstant(date)).toBe('2026-10-26T02:30:00.000Z');
  });

  it('rejects date-only and invalid strings', () => {
    expect(parseInstant('2026-10-26')).toBeNull();
    expect(parseInstant('nope')).toBeNull();
    expect(parseInstant('')).toBeNull();
    expect(normalizeInstant('nope')).toBeNull();
  });
});
