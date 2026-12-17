import { rulesSchema } from '../../data';
import { RULE_PRESETS, type Rules } from './rules-model';

// The form keeps rules as the JSON text a saved view round-trips; '' uses the organization's rules.
export function rulesToText(rules: Rules | null): string {
  return rules ? JSON.stringify(rules, null, 2) : '';
}

export function parseRules(text: string): { rules: Rules | null; error: string | null } {
  if (!text.trim()) return { rules: null, error: null };
  let value: unknown;
  try {
    value = JSON.parse(text);
  } catch {
    return { rules: null, error: 'The JSON has a syntax error.' };
  }
  const parsed = rulesSchema.safeParse(value);
  if (!parsed.success) {
    const issue = parsed.error.issues[0];
    const where = issue?.path.length ? ` at ${issue.path.join('.')}` : '';
    return { rules: null, error: `The rules don't match the expected format${where}.` };
  }
  const problem = ruleProblem(parsed.data);
  return problem ? { rules: null, error: problem } : { rules: parsed.data, error: null };
}

// The scorer's own limits, so a rule set is rejected here rather than by the server.
export function ruleProblem(rules: Rules): string | null {
  const weights = [
    ...rules.basePoints.map(rule => rule.points),
    ...rules.multipliers.map(rule => rule.factor),
    ...rules.reviewStateWeights.map(rule => rule.weight),
  ];
  if (weights.some(value => !Number.isFinite(value) || value < 0)) {
    return 'Points, multipliers and weights must be 0 or more.';
  }
  const { decayFactor, floorFraction } = rules.diminishingReturns;
  if ([decayFactor, floorFraction].some(value => value < 0 || value > 1)) {
    return 'Weekly decay and floor must be between 0 and 1.';
  }
  if (rules.spamPenalty > 0 || rules.prClosedNoMergePenalty > 0) {
    return 'Penalties take points away, so they must be 0 or less.';
  }
  return null;
}

// Entry order and zero entries don't change scoring, so they don't stop a preset from matching.
function normalize(rules: Rules): string {
  const by =
    <T>(key: (item: T) => string) =>
    (a: T, b: T) =>
      key(a).localeCompare(key(b));
  return JSON.stringify({
    ...rules,
    basePoints: rules.basePoints.filter(r => r.points !== 0).sort(by(r => r.type)),
    dailyQuotas: [...rules.dailyQuotas].sort(by(r => r.type)),
    reviewStateWeights: [...rules.reviewStateWeights].sort(by(r => r.state)),
    zeroPointConditions: rules.zeroPointConditions.filter(r => r.enabled).sort(by(r => r.kind)),
  });
}

export function presetOf(rules: Rules | null): string | null {
  if (!rules) return 'organization';
  const key = normalize(rules);
  return RULE_PRESETS.find(preset => normalize(preset.rules) === key)?.id ?? null;
}
