import { useId } from 'react';

import { Checkbox, Field, FieldLabel } from '@/components/ui';

interface Props {
  label: string;
  checked: boolean;
  onChange: (checked: boolean) => void;
  ref?: (element: HTMLElement | null) => void;
}

export function CheckField({ label, checked, onChange, ref }: Props) {
  const id = useId();
  return (
    <Field orientation="horizontal" className="items-start">
      <Checkbox id={id} ref={ref} checked={checked} onCheckedChange={onChange} className="mt-0.5" />
      <FieldLabel htmlFor={id} className="font-normal">
        {label}
      </FieldLabel>
    </Field>
  );
}
