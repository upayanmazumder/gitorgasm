import { StatusLabel, Timestamp } from '@/components/common';

import type { Organization } from '../model';

interface Props {
  organization: Pick<Organization, 'suspended' | 'last_synced_at'>;
}

export function SyncState({ organization }: Props) {
  if (organization.suspended)
    return (
      <StatusLabel tone="error" className="relative z-10">
        Suspended
      </StatusLabel>
    );
  if (organization.last_synced_at === null)
    return (
      <StatusLabel tone="working" className="relative z-10">
        First sync pending
      </StatusLabel>
    );

  return (
    <div className="flex flex-wrap items-center gap-2 text-sm text-muted-foreground">
      <StatusLabel tone="success" className="relative z-10">
        Synced
      </StatusLabel>
      <Timestamp value={organization.last_synced_at} className="relative z-10" />
    </div>
  );
}
