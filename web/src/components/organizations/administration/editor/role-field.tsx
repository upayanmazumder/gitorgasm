import type { Role } from '../data';
import { ROLE_LABELS } from '../draft';
import { OptionGroup } from './option-group';

interface Props {
  role: Role | null;
  org: string;
  onChange: (role: Role) => void;
}

export function RoleField({ role, org, onChange }: Props) {
  return (
    <OptionGroup
      legend="New role"
      value={role}
      onChange={onChange}
      options={[
        {
          value: 'member',
          label: ROLE_LABELS.member,
          description: `A regular member of ${org}. Owners in this change lose owner access.`,
        },
        {
          value: 'admin',
          label: ROLE_LABELS.admin,
          description: `Full admin access to ${org}.`,
        },
      ]}
    />
  );
}
