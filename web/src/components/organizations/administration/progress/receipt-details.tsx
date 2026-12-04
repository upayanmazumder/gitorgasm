import { KeyValueList } from '@/components/common';
import { Button } from '@/components/ui';

import type { Operation } from '../data';
import { ROLE_LABELS } from '../draft';

interface Props {
  operation: Operation;
  onOpen: (id: string) => void;
}

export function ReceiptDetails({ operation, onOpen }: Props) {
  const sourcePlan = operation.plan_of;
  const items = [
    { label: 'Request', value: operation.id },
    {
      label: 'Type',
      value: operation.mode === 'plan' ? 'Preview — changes nothing on GitHub' : 'Applied change',
    },
    ...(operation.team_slug ? [{ label: 'Team', value: operation.team_slug }] : []),
    ...(operation.kind === 'organization_role' && operation.role
      ? [{ label: 'New role', value: ROLE_LABELS[operation.role] }]
      : []),
    ...Object.entries(operation.payload).map(([field, value]) => ({
      label: `Team ${field}`,
      value: (
        <span className="whitespace-pre-wrap">
          {value === '' ? '(empty — clears the description)' : value}
        </span>
      ),
    })),
  ];

  return (
    <div className="space-y-3">
      <KeyValueList items={items} columns={2} />
      {operation.kind === 'team_update' && (
        <p className="text-sm text-muted-foreground">Only the team fields listed above change.</p>
      )}
      {sourcePlan && (
        <Button variant="outline" size="sm" onClick={() => onOpen(sourcePlan)}>
          Open the preview
        </Button>
      )}
    </div>
  );
}
