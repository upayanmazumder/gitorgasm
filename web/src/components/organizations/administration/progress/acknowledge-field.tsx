import { useId } from 'react';

import { Checkbox, Field, FieldLabel } from '@/components/ui';

import type { Acknowledgment } from '../draft';

const LABELS: Record<Acknowledgment, string> = {
  owner: 'I understand this gives full Owner access to the organization.',
  destructive: 'I understand this removes, cancels, or deletes what I picked.',
  outsiders: 'I understand GitHub may invite people who are not members.',
};

interface Props {
  kind: Acknowledgment;
  checked: boolean;
  onChange: (checked: boolean) => void;
}

export function AcknowledgeField({ kind, checked, onChange }: Props) {
  const id = useId();
  return (
    <Field orientation="horizontal">
      <Checkbox id={id} checked={checked} onCheckedChange={value => onChange(value === true)} />
      <FieldLabel htmlFor={id} className="font-normal">
        {LABELS[kind]}
      </FieldLabel>
    </Field>
  );
}
