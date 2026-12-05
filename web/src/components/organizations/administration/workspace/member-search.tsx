import { useId } from 'react';
import { Search, X } from 'lucide-react';

import {
  Field,
  FieldLabel,
  InputGroup,
  InputGroupAddon,
  InputGroupButton,
  InputGroupInput,
} from '@/components/ui';

interface Props {
  value: string;
  onChange: (value: string) => void;
  onClear: () => void;
}

export function MemberSearch({ value, onChange, onClear }: Props) {
  const id = useId();
  return (
    <Field>
      <FieldLabel htmlFor={id} className="sr-only">
        Find a member
      </FieldLabel>
      <InputGroup className="max-w-md">
        <InputGroupAddon>
          <Search aria-hidden="true" />
        </InputGroupAddon>
        <InputGroupInput
          id={id}
          type="search"
          maxLength={100}
          placeholder="Find a member"
          value={value}
          onChange={event => onChange(event.target.value)}
          className="[&::-webkit-search-cancel-button]:appearance-none"
        />
        {value !== '' && (
          <InputGroupAddon align="inline-end">
            <InputGroupButton size="icon-xs" aria-label="Clear search" onClick={onClear}>
              <X aria-hidden="true" />
            </InputGroupButton>
          </InputGroupAddon>
        )}
      </InputGroup>
    </Field>
  );
}
