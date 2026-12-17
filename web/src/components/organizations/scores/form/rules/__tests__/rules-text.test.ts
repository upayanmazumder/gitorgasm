import { describe, expect, it } from 'vitest';

import { pointsOf, RULE_PRESETS, withPoints, withQuota } from '../rules-model';
import { parseRules, presetOf, rulesToText } from '../rules-text';

const [balanced, code, review] = RULE_PRESETS.map(preset => preset.rules);

describe('rule presets', () => {
  it('weights code and reviews as agreed and keeps the rest balanced', () => {
    expect(pointsOf(code!, 'pr_merge')).toBe(6);
    expect(pointsOf(code!, 'commit')).toBe(2);
    expect(pointsOf(review!, 'review')).toBe(5);
    expect(pointsOf(review!, 'review_comment')).toBe(1);
    expect(pointsOf(review!, 'issue_open')).toBe(pointsOf(balanced!, 'issue_open'));
  });

  it('recognizes a preset whatever the entry order, and custom rules otherwise', () => {
    expect(presetOf(null)).toBe('organization');
    const reordered = { ...code!, basePoints: [...code!.basePoints].reverse() };
    expect(presetOf(reordered)).toBe('code');
    const states = [...code!.reviewStateWeights].reverse();
    expect(presetOf({ ...code!, reviewStateWeights: states })).toBe('code');
    expect(presetOf(withPoints(balanced!, { comment: 0 }))).toBe('balanced');
    expect(presetOf(withQuota(balanced!, 'commit', null))).toBeNull();
  });
});

describe('parseRules', () => {
  it('round-trips rules and treats blank as the organization rules', () => {
    expect(parseRules(rulesToText(balanced!)).rules).toEqual(balanced);
    expect(parseRules('  ')).toEqual({ rules: null, error: null });
  });

  it('explains syntax, shape and range problems', () => {
    expect(parseRules('{').error).toMatch(/syntax error/);
    expect(parseRules('{"spamPenalty":0}').error).toMatch(/expected format/);
    const negative = withPoints(balanced!, { commit: -1 });
    expect(parseRules(rulesToText(negative)).error).toMatch(/0 or more/);
    const penalty = { ...balanced!, spamPenalty: 2 };
    expect(parseRules(rulesToText(penalty)).error).toMatch(/at spamPenalty/);
  });
});
