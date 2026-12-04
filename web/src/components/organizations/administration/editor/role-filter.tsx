import { useId } from 'react';

import {
  Field,
  FieldLabel,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui';

import type { MemberRole } from '../data';

const ITEMS: ReadonlyArray<{ value: MemberRole; label: string }> = [
  { value: 'all', label: 'All roles' },
  { value: 'member', label: 'Members' },
  { value: 'admin', label: 'Owners' },
];

interface Props {
  label: string;
  value: MemberRole;
  onChange: (role: MemberRole) => void;
}

export function RoleFilter({ label, value, onChange }: Props) {
  const id = useId();
  return (
    <Field className="w-auto">
      <FieldLabel htmlFor={id}>{label}</FieldLabel>
      <Select items={ITEMS} value={value} onValueChange={next => onChange(next as MemberRole)}>
        <SelectTrigger id={id} className="min-w-36">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {ITEMS.map(item => (
            <SelectItem key={item.value} value={item.value}>
              {item.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </Field>
  );
}
