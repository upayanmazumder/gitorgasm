import type { Role } from '../data';

export function roleLabel(role: Role) {
  return role === 'admin' ? 'Owner' : 'Member';
}
