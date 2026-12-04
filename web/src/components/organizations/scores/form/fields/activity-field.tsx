'use client';

import { useId } from 'react';

import { Field, FieldTitle, ToggleGroup, ToggleGroupItem } from '@/components/ui';

const CATEGORIES = [
  { value: 'all', label: 'All' },
  { value: 'code', label: 'Code' },
  { value: 'reviews', label: 'Reviews' },
  { value: 'issues', label: 'Issues' },
];

interface Props {
  value: string;
  onChange: (value: string) => void;
}

export function ActivityField({ value, onChange }: Props) {
  const id = useId();
  return (
    <Field className="w-auto">
      <FieldTitle id={id}>Activity</FieldTitle>
      <ToggleGroup
        aria-labelledby={id}
        variant="outline"
        spacing={0}
        value={[value]}
        // A single-choice group: ignore the empty value from pressing the active item again.
        onValueChange={next => next[0] && onChange(next[0])}
      >
        {CATEGORIES.map(category => (
          <ToggleGroupItem key={category.value} value={category.value}>
            {category.label}
          </ToggleGroupItem>
        ))}
      </ToggleGroup>
    </Field>
  );
}
