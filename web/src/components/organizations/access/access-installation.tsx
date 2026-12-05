import { KeyValueList, SectionCard, StatusLabel } from '@/components/common';
import { Button } from '@/components/ui';

import type { InstallationAccess } from './schemas';

interface Props {
  access: InstallationAccess;
  checking: boolean;
  onCheck: () => void;
}

export function AccessInstallation({ access, checking, onCheck }: Props) {
  return (
    <SectionCard
      title="Installation"
      actions={
        <Button variant="outline" size="sm" disabled={checking} onClick={onCheck}>
          {checking ? 'Checking…' : 'Re-check access'}
        </Button>
      }
    >
      <KeyValueList
        columns={3}
        items={[
          {
            label: 'Status',
            value: (
              <StatusLabel tone={access.suspended ? 'error' : 'success'}>
                {access.suspended ? 'Suspended' : 'Active'}
              </StatusLabel>
            ),
          },
          {
            label: 'Repositories',
            value: access.repository_selection === 'all' ? 'All repositories' : 'Selected only',
          },
          {
            label: 'Installation ID',
            value: <span className="tabular">{access.installation_id}</span>,
          },
        ]}
      />
    </SectionCard>
  );
}
