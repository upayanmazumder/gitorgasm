import { useId } from 'react';

import {
  Field,
  FieldContent,
  FieldDescription,
  FieldLabel,
  FieldLegend,
  FieldSet,
  FieldTitle,
  RadioGroup,
  RadioGroupItem,
} from '@/components/ui';
import { cn } from '@/lib/utils';

export interface Option<T extends string> {
  value: T;
  label: string;
  description?: string;
}

interface Props<T extends string> {
  legend: string;
  value: T | null;
  options: readonly Option<T>[];
  onChange: (value: T) => void;
  columns?: 1 | 2 | 3;
}

const GRID = { 1: '', 2: 'md:grid-cols-2', 3: 'md:grid-cols-3' };

export function OptionGroup<T extends string>({
  legend,
  value,
  options,
  onChange,
  columns = 2,
}: Props<T>) {
  const prefix = useId();
  return (
    <FieldSet className="min-w-0">
      <FieldLegend variant="label">{legend}</FieldLegend>
      <RadioGroup
        value={value}
        onValueChange={next => onChange(next as T)}
        className={cn('gap-2', GRID[columns])}
      >
        {options.map(option => {
          const id = `${prefix}-${option.value}`;
          return (
            <FieldLabel key={option.value} htmlFor={id}>
              <Field orientation="horizontal" className="px-4 py-3">
                <RadioGroupItem
                  id={id}
                  value={option.value}
                  aria-labelledby={`${id}-label`}
                  aria-describedby={option.description ? `${id}-help` : undefined}
                />
                <FieldContent>
                  <FieldTitle id={`${id}-label`}>{option.label}</FieldTitle>
                  {option.description && (
                    <FieldDescription id={`${id}-help`}>{option.description}</FieldDescription>
                  )}
                </FieldContent>
              </Field>
            </FieldLabel>
          );
        })}
      </RadioGroup>
    </FieldSet>
  );
}
