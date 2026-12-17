'use client';

import { Field, FieldLabel, FieldLegend, FieldSet, Switch } from '@/components/ui';

import { RuleNumber } from './rule-number';
import { withZero, zeroOf, type Rules, type ZeroKind } from './rules-model';

interface Props {
  rules: Rules;
  onChange: (rules: Rules) => void;
}

const ZERO_LABELS: Record<ZeroKind, string> = {
  bot_activity: 'Bot activity',
  self_review: 'Reviews of your own pull request',
  self_merge: 'Merging your own pull request',
  issue_closed_no_pr: 'Issues closed without a pull request',
  pr_closed_no_merge: 'Pull requests closed without merging',
};

// Penalties are stored as negative numbers; the fields show the points taken away.
const away = (value: number) => (value === 0 ? 0 : -value);

export function RuleLimits({ rules, onChange }: Props) {
  const weekly = rules.diminishingReturns;
  const setWeekly = (key: keyof typeof weekly, value: number | null) =>
    onChange({ ...rules, diminishingReturns: { ...weekly, [key]: value ?? 0 } });
  const number = (
    id: string,
    label: string,
    value: number,
    commit: (v: number) => void,
    limits: { max?: number; whole?: boolean } = {}
  ) => (
    <Field orientation="horizontal" className="justify-between">
      <FieldLabel htmlFor={id}>{label}</FieldLabel>
      <RuleNumber
        id={id}
        label={label}
        value={value}
        min={0}
        step={limits.whole ? 1 : 0.05}
        {...limits}
        onCommit={v => commit(v ?? 0)}
      />
    </Field>
  );
  return (
    <div className="grid gap-6 md:grid-cols-2">
      <FieldSet>
        <FieldLegend variant="label">Each week</FieldLegend>
        {number(
          'rule-weekly',
          'Full points for this many events',
          weekly.weeklyThreshold,
          v => setWeekly('weeklyThreshold', v),
          { whole: true }
        )}
        {number(
          'rule-decay',
          'Points lost per extra event (0 to 1)',
          weekly.decayFactor,
          v => setWeekly('decayFactor', v),
          { max: 1 }
        )}
        {number(
          'rule-floor',
          'Lowest share of points (0 to 1)',
          weekly.floorFraction,
          v => setWeekly('floorFraction', v),
          { max: 1 }
        )}
        {number('rule-spam', 'Points removed per spam event', away(rules.spamPenalty), v =>
          onChange({ ...rules, spamPenalty: away(v) })
        )}
        {number(
          'rule-closed',
          'Points removed per PR closed unmerged',
          away(rules.prClosedNoMergePenalty),
          v => onChange({ ...rules, prClosedNoMergePenalty: away(v) })
        )}
      </FieldSet>
      <FieldSet>
        <FieldLegend variant="label">Scores 0 points</FieldLegend>
        {(Object.keys(ZERO_LABELS) as ZeroKind[]).map(kind => (
          <Field key={kind} orientation="horizontal">
            <Switch
              id={`rule-zero-${kind}`}
              checked={zeroOf(rules, kind)}
              onCheckedChange={checked => onChange(withZero(rules, kind, checked))}
            />
            <FieldLabel htmlFor={`rule-zero-${kind}`}>{ZERO_LABELS[kind]}</FieldLabel>
          </Field>
        ))}
      </FieldSet>
    </div>
  );
}
