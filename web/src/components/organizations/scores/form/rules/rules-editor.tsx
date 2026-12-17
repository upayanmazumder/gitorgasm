'use client';

import { FieldDescription, FieldLabel, ToggleGroup, ToggleGroupItem } from '@/components/ui';

import { RuleLimits } from './rule-limits';
import { RulePoints } from './rule-points';
import { RulesJson } from './rules-json';
import { RULE_PRESETS, type Rules } from './rules-model';
import { parseRules, presetOf, rulesToText } from './rules-text';

interface Props {
  value: string;
  onChange: (value: string) => void;
}

const CHOICES = [{ id: 'organization', label: 'Organization rules' }, ...RULE_PRESETS];

export function RulesEditor({ value, onChange }: Props) {
  const { rules, error } = parseRules(value);
  const preset = error ? null : presetOf(rules);
  const set = (next: Rules) => onChange(rulesToText(next));
  const choose = (id: string | undefined) => {
    if (id === 'organization') onChange('');
    const match = RULE_PRESETS.find(choice => choice.id === id);
    if (match) set(structuredClone(match.rules) as Rules);
  };
  return (
    <div className="space-y-4">
      <div className="space-y-2">
        <FieldLabel id="score-rules-preset">Scoring rules</FieldLabel>
        <ToggleGroup
          aria-labelledby="score-rules-preset"
          variant="outline"
          size="sm"
          className="flex-wrap"
          value={preset ? [preset] : []}
          onValueChange={next => choose(next[0])}
        >
          {CHOICES.map(choice => (
            <ToggleGroupItem key={choice.id} value={choice.id}>
              {choice.label}
            </ToggleGroupItem>
          ))}
        </ToggleGroup>
        <FieldDescription>
          {error
            ? `These rules can't be shown here: ${error}`
            : !rules
              ? 'Uses the rules this organization scores with. Pick a preset to adjust points.'
              : preset
                ? 'Edit any number below to make your own rules.'
                : 'Custom rules.'}
        </FieldDescription>
      </div>
      {rules && <RulePoints rules={rules} onChange={set} />}
      {rules && <RuleLimits rules={rules} onChange={set} />}
      <RulesJson value={value} onApply={onChange} />
    </div>
  );
}
