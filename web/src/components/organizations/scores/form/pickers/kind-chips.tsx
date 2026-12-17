'use client';

import { FieldDescription, FieldLabel, ToggleGroup, ToggleGroupItem } from '@/components/ui';

import { COUNT_LABELS } from '../../../analytics';
import { activityKindSchema } from '../../data';

interface Props {
  value: string[];
  onChange: (value: string[]) => void;
}

const KINDS = activityKindSchema.options;

export function KindChips({ value, onChange }: Props) {
  return (
    <>
      <FieldLabel id="score-kinds-label">Event kinds</FieldLabel>
      <ToggleGroup
        multiple
        aria-labelledby="score-kinds-label"
        aria-describedby="score-kinds-hint"
        variant="outline"
        size="sm"
        className="flex-wrap"
        value={value}
        onValueChange={next => onChange(KINDS.filter(kind => next.includes(kind)))}
      >
        {KINDS.map(kind => (
          <ToggleGroupItem key={kind} value={kind}>
            {COUNT_LABELS[kind]}
          </ToggleGroupItem>
        ))}
      </ToggleGroup>
      <FieldDescription id="score-kinds-hint">Leave all off to count every kind.</FieldDescription>
    </>
  );
}
