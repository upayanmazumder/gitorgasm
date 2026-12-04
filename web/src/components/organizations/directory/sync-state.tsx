import { StatusBadge, Timestamp } from '@/components/common';

import type { Organization } from '../model';

interface Props {
  organization: Pick<Organization, 'suspended' | 'last_synced_at'>;
}

export function SyncState({ organization }: Props) {
  if (organization.suspended) return <StatusBadge tone="error">Suspended</StatusBadge>;
  if (organization.last_synced_at === null)
    return <StatusBadge tone="working">First sync pending</StatusBadge>;

  return (
    <div className="flex flex-wrap items-center gap-2 text-sm text-muted-foreground">
      <StatusBadge tone="success">Synced</StatusBadge>
      <Timestamp value={organization.last_synced_at} className="relative z-10" />
    </div>
  );
}
