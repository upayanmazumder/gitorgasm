'use client';

import { useId } from 'react';

import {
  Combobox,
  ComboboxChip,
  ComboboxChips,
  ComboboxContent,
  ComboboxEmpty,
  ComboboxInput,
  ComboboxItem,
  ComboboxList,
  ComboboxValue,
  FieldDescription,
  FieldLabel,
} from '@/components/ui';

import type { PickerOption } from './use-picker-options';

interface Props {
  id: string;
  label: string;
  placeholder: string;
  selected: PickerOption[];
  options: PickerOption[];
  text: string;
  onText: (text: string) => void;
  onOpen: () => void;
  onChange: (values: string[]) => void;
  loading: boolean;
  failed: boolean;
}

const same = (a: PickerOption, b: PickerOption) => a.value === b.value;

// The server filters the options, so the list shows what it returned for the typed text.
export function MultiPicker(props: Props) {
  const { id, label, placeholder, selected, options, text, loading, failed } = props;
  const hint = useId();
  const empty = failed ? "Couldn't load suggestions." : loading ? 'Searching…' : 'No matches.';
  return (
    <>
      <FieldLabel htmlFor={id}>{label}</FieldLabel>
      <Combobox
        multiple
        items={options}
        filter={null}
        value={selected}
        onValueChange={values => props.onChange(values.map(option => option.value))}
        inputValue={text}
        onInputValueChange={props.onText}
        onOpenChange={open => open && props.onOpen()}
        isItemEqualToValue={same}
        itemToStringLabel={option => option.label}
      >
        <ComboboxChips>
          <ComboboxValue>
            {(values: PickerOption[]) =>
              values.map(option => (
                <ComboboxChip key={option.value} aria-label={option.label}>
                  {option.label}
                </ComboboxChip>
              ))
            }
          </ComboboxValue>
          <ComboboxInput
            id={id}
            placeholder={selected.length ? '' : placeholder}
            aria-describedby={hint}
          />
        </ComboboxChips>
        <ComboboxContent>
          <ComboboxEmpty>{empty}</ComboboxEmpty>
          <ComboboxList>
            {(option: PickerOption) => (
              <ComboboxItem key={option.value} value={option}>
                {option.label}
              </ComboboxItem>
            )}
          </ComboboxList>
        </ComboboxContent>
      </Combobox>
      <FieldDescription id={hint}>Pick one or more. Leave empty for all.</FieldDescription>
    </>
  );
}
