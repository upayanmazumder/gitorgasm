import { describe, expect, it } from 'vitest';

import { daily } from '@/test/fixtures/scores';

import { resultsBadge, resultsMessage } from '../results-status';

describe('results status for a stale result', () => {
  const result = { ...daily, fresh: false, stale: true };

  it('says the scores are updating and the last results stay visible', () => {
    expect(resultsBadge({ result, stale: true, pending: false })).toEqual({
      tone: 'working',
      label: 'Updating…',
    });
    expect(resultsMessage({ result, stale: true, pending: false })).toBe(
      'Showing the last results for these filters while new scores are prepared.'
    );
  });

  it('keeps the usual copy for a current result', () => {
    const current = { ...daily, fresh: true };
    expect(resultsBadge({ result: current, stale: false, pending: false }).label).toBe(
      'Up to date'
    );
    expect(resultsMessage({ result: current, stale: false, pending: false })).toBeNull();
  });
});
