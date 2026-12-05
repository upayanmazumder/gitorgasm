import { FilterSelect } from '@/components/common';

import type { RepositoryKind, Visibility } from './use-repository-filters';

const VISIBILITY_OPTIONS: { value: Visibility; label: string }[] = [
  { value: 'all', label: 'All' },
  { value: 'public', label: 'Public' },
  { value: 'private', label: 'Private' },
];

export const KIND_OPTIONS: { value: RepositoryKind; label: string }[] = [
  { value: 'all', label: 'All' },
  { value: 'source', label: 'Sources' },
  { value: 'fork', label: 'Forks' },
  { value: 'archived', label: 'Archived' },
];

interface Props {
  visibility: Visibility;
  kind: RepositoryKind;
  onVisibilityChange(visibility: Visibility): void;
  onKindChange(kind: RepositoryKind): void;
}

export function RepositoryFilters({ visibility, kind, onVisibilityChange, onKindChange }: Props) {
  return (
    <>
      <FilterSelect
        label="Visibility"
        value={visibility}
        options={VISIBILITY_OPTIONS}
        onChange={onVisibilityChange}
      />
      <FilterSelect label="Type" value={kind} options={KIND_OPTIONS} onChange={onKindChange} />
    </>
  );
}
