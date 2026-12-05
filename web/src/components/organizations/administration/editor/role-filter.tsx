import { FilterSelect } from '@/components/common';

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
  return <FilterSelect label={label} value={value} options={ITEMS} onChange={onChange} />;
}
