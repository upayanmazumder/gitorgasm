'use client';

import { MultiPicker } from './multi-picker';
import { usePickerSearch, useRepositoryOptions } from './use-picker-options';

interface Props {
  login: string;
  value: string[];
  onChange: (value: string[]) => void;
}

export function RepositoryPicker({ login, value, onChange }: Props) {
  const search = usePickerSearch();
  const options = useRepositoryOptions(login, search.q, search.opened);
  return (
    <MultiPicker
      id="score-repository"
      label="Repositories"
      placeholder="Search repositories"
      selected={value.map(name => ({ value: name, label: name }))}
      options={options.data ?? []}
      text={search.text}
      onText={search.setText}
      onOpen={search.onOpen}
      onChange={onChange}
      loading={options.isFetching}
      failed={options.isError}
    />
  );
}
