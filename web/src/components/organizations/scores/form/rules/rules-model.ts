import type { ScoreQuery } from '../../data';
import { activityKindSchema } from '../../data';

export type Rules = NonNullable<ScoreQuery['rules']>;
export type RuleKind = Rules['basePoints'][number]['type'];
export type ZeroKind = Rules['zeroPointConditions'][number]['kind'];

export const RULE_KINDS = activityKindSchema.options;

// Mirrors the scorer's balanced defaults (scoring/src/model/rules/defaults.rs).
const balanced: Rules = {
  basePoints: [
    { type: 'commit', points: 1 },
    { type: 'pr_open', points: 4 },
    { type: 'pr_merge', points: 4 },
    { type: 'review', points: 3 },
    { type: 'issue_open', points: 2 },
    { type: 'issue_close', points: 1 },
  ],
  multipliers: [],
  reviewStateWeights: ['approved', 'changes_requested', 'commented'].map(state => ({
    state,
    weight: 1,
  })),
  dailyQuotas: (
    ['commit', 'pr_open', 'pr_merge', 'review', 'issue_open', 'issue_close'] as const
  ).map(type => ({ type, limit: 10 })),
  diminishingReturns: { weeklyThreshold: 20, decayFactor: 0.05, floorFraction: 0.25 },
  zeroPointConditions: [
    { kind: 'bot_activity', enabled: true },
    { kind: 'self_review', enabled: true },
  ],
  spamPenalty: 0,
  prClosedNoMergePenalty: 0,
};

export function pointsOf(rules: Rules, kind: RuleKind): number {
  return rules.basePoints.find(rule => rule.type === kind)?.points ?? 0;
}

export function withPoints(rules: Rules, changes: Partial<Record<RuleKind, number>>): Rules {
  const kept = rules.basePoints.filter(rule => !(rule.type in changes));
  const added = Object.entries(changes).map(([type, points]) => ({
    type: type as RuleKind,
    points: points ?? 0,
  }));
  return { ...rules, basePoints: [...kept, ...added] };
}

export function quotaOf(rules: Rules, kind: RuleKind): number | null {
  return rules.dailyQuotas.find(rule => rule.type === kind)?.limit ?? null;
}

export function withQuota(rules: Rules, kind: RuleKind, limit: number | null): Rules {
  const kept = rules.dailyQuotas.filter(rule => rule.type !== kind);
  return { ...rules, dailyQuotas: limit === null ? kept : [...kept, { type: kind, limit }] };
}

export function zeroOf(rules: Rules, kind: ZeroKind): boolean {
  return rules.zeroPointConditions.find(rule => rule.kind === kind)?.enabled ?? false;
}

export function withZero(rules: Rules, kind: ZeroKind, enabled: boolean): Rules {
  const kept = rules.zeroPointConditions.filter(rule => rule.kind !== kind);
  return { ...rules, zeroPointConditions: [...kept, { kind, enabled }] };
}

export const RULE_PRESETS = [
  { id: 'balanced', label: 'Balanced', rules: balanced },
  {
    id: 'code',
    label: 'Code first',
    rules: withPoints(balanced, { commit: 2, pr_open: 4, pr_merge: 6, review: 2 }),
  },
  {
    id: 'review',
    label: 'Review first',
    rules: withPoints(balanced, { review: 5, review_comment: 1, pr_open: 3, pr_merge: 3 }),
  },
] as const;
