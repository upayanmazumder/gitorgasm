'use client';

import { useState } from 'react';

import { FieldError, Input } from '@/components/ui';

interface Props {
  id: string;
  label: string;
  value: number | null;
  onCommit: (value: number | null) => void;
  min?: number;
  max?: number;
  step?: number;
  whole?: boolean;
  // Blank is allowed and commits null, for limits that can be switched off.
  optional?: boolean;
  className?: string;
}

function problem(text: string, { min, max, whole, optional }: Props): string | null {
  if (!text.trim()) return optional ? null : 'Enter a number.';
  const value = Number(text);
  if (!Number.isFinite(value)) return 'Enter a number.';
  if (whole && !Number.isInteger(value)) return 'Enter a whole number.';
  if (min !== undefined && value < min) return `Use ${min} or more.`;
  if (max !== undefined && value > max) return `Use ${max} or less.`;
  return null;
}

// Keeps what is typed and only passes on valid numbers, so the rules are never invalid.
export function RuleNumber(props: Props) {
  const { id, label, value, min, max, step = 1, className } = props;
  const shown = value === null ? '' : String(value);
  const [text, setText] = useState(shown);
  const [seen, setSeen] = useState(shown);
  if (shown !== seen) {
    setSeen(shown);
    setText(shown);
  }
  const error = problem(text, props);
  const change = (next: string) => {
    setText(next);
    if (problem(next, props)) return;
    const committed = next.trim() ? Number(next) : null;
    setSeen(committed === null ? '' : String(committed));
    props.onCommit(committed);
  };
  return (
    <div className={className}>
      <Input
        id={id}
        aria-label={label}
        type="number"
        inputMode="decimal"
        min={min}
        max={max}
        step={step}
        value={text}
        onChange={event => change(event.target.value)}
        aria-invalid={error ? true : undefined}
        aria-describedby={error ? `${id}-error` : undefined}
        className="w-24"
      />
      {error && <FieldError id={`${id}-error`}>{error}</FieldError>}
    </div>
  );
}
