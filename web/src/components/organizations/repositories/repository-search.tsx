'use client';

import { useId } from 'react';
import { Search, X } from 'lucide-react';

import { StatusBadge } from '@/components/common';
import {
  Field,
  FieldDescription,
  FieldLabel,
  InputGroup,
  InputGroupAddon,
  InputGroupButton,
  InputGroupInput,
} from '@/components/ui';

interface Props {
  value: string;
  updating: boolean;
  onChange(value: string): void;
  onClear(): void;
}

export function RepositorySearch({ value, updating, onChange, onClear }: Props) {
  const inputId = useId();
  const hintId = useId();
  const statusId = useId();
  return (
    <Field>
      <FieldLabel htmlFor={inputId} className="sr-only">
        Search repositories
      </FieldLabel>
      <div className="flex flex-wrap items-center gap-3">
        <InputGroup className="max-w-md flex-1">
          <InputGroupAddon>
            <Search aria-hidden="true" />
          </InputGroupAddon>
          <InputGroupInput
            id={inputId}
            type="search"
            maxLength={100}
            value={value}
            aria-describedby={updating ? `${hintId} ${statusId}` : hintId}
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
        {updating && (
          <div id={statusId} role="status">
            <StatusBadge tone="working">Updating</StatusBadge>
          </div>
        )}
      </div>
      <FieldDescription id={hintId}>Search by repository name.</FieldDescription>
    </Field>
  );
}
