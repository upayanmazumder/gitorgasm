'use client';

import { useState } from 'react';

import { MultiPicker } from './multi-picker';
import { useContributorOptions, usePickerSearch } from './use-picker-options';

interface Props {
  login: string;
  value: string[];
  onChange: (value: string[]) => void;
}

// Filters keep GitHub user IDs, which survive renames; the picker shows the logins it has seen.
export function ContributorPicker({ login, value, onChange }: Props) {
  const search = usePickerSearch();
  const options = useContributorOptions(login, search.q, search.opened);
  const [names, setNames] = useState<Record<string, string>>({});
  const found = options.data ?? [];
  if (found.some(option => names[option.value] !== option.label)) {
    setNames({ ...names, ...Object.fromEntries(found.map(o => [o.value, o.label])) });
  }
  return (
    <MultiPicker
      id="score-user"
      label="Contributors"
      placeholder="Search by login"
      selected={value.map(id => ({ value: id, label: names[id] ?? `User ${id}` }))}
      options={found}
      text={search.text}
      onText={search.setText}
      onOpen={search.onOpen}
      onChange={onChange}
      loading={options.isFetching}
      failed={options.isError}
    />
  );
}
