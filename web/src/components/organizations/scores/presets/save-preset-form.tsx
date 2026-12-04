'use client';

import type { FormEvent } from 'react';

import { Button, Field, FieldDescription, FieldLabel, Input } from '@/components/ui';

import { PROTECTED_PRESET } from './preset-row';

interface Props {
  name: string;
  busy: boolean;
  onNameChange: (name: string) => void;
  onSave: () => void;
}

export function SavePresetForm({ name, busy, onNameChange, onSave }: Props) {
  const isProtected = name.trim() === PROTECTED_PRESET;
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    onSave();
  }
  return (
    <form onSubmit={submit} className="flex flex-wrap items-end gap-3">
      <Field className="min-w-0 flex-1">
        <FieldLabel htmlFor="preset-name">View name</FieldLabel>
        <Input
          id="preset-name"
          value={name}
          maxLength={80}
          onChange={event => onNameChange(event.target.value)}
        />
        {isProtected && (
          <FieldDescription>The Default view can&apos;t be changed.</FieldDescription>
        )}
      </Field>
      <Button type="submit" variant="outline" disabled={busy || !name.trim() || isProtected}>
        Save current filters
      </Button>
    </form>
  );
}
