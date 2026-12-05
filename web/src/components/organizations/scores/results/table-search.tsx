'use client';

import { useEffect, useRef, useState } from 'react';

import { Field, FieldLabel, Input } from '@/components/ui';

const DEBOUNCE_MS = 300;

interface Props {
  value: string;
  onChange: (value: string) => void;
}

export function TableSearch({ value, onChange }: Props) {
  const [text, setText] = useState(value);
  const [seen, setSeen] = useState(value);
  // An outside change, such as Reset, replaces what was typed.
  if (value !== seen) {
    setSeen(value);
    setText(value);
  }
  const latest = useRef(onChange);
  useEffect(() => {
    latest.current = onChange;
  });
  useEffect(() => {
    if (text === value) return;
    const timer = setTimeout(() => latest.current(text), DEBOUNCE_MS);
    return () => clearTimeout(timer);
  }, [text, value]);
  return (
    <Field className="max-w-sm">
      <FieldLabel htmlFor="score-table-search">Find in table</FieldLabel>
      <Input
        id="score-table-search"
        type="search"
        value={text}
        onChange={event => setText(event.target.value)}
      />
    </Field>
  );
}
