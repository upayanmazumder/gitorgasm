import { Button } from '@/components/ui';

import type { Operation } from '../data';
import { ROLE_LABELS } from '../draft';

interface Props {
  operation: Operation;
  onOpen: (id: string) => void;
}

export function ReceiptDetails({ operation, onOpen }: Props) {
  const sourcePlan = operation.plan_of;
  return (
    <div className="space-y-3">
      <dl className="grid gap-x-6 gap-y-2 md:grid-cols-[max-content_1fr]">
        <dt className="text-sm font-medium text-muted-foreground">Receipt</dt>
        <dd className="wrap-anywhere">{operation.id}</dd>
        <dt className="text-sm font-medium text-muted-foreground">Mode</dt>
        <dd>{operation.mode === 'plan' ? 'Plan only — no GitHub writes' : 'Execution'}</dd>
        {operation.team_slug && (
          <>
            <dt className="text-sm font-medium text-muted-foreground">Team slug</dt>
            <dd className="wrap-anywhere">{operation.team_slug}</dd>
          </>
        )}
        {operation.kind === 'organization_role' && operation.role && (
          <>
            <dt className="text-sm font-medium text-muted-foreground">Requested role</dt>
            <dd>{ROLE_LABELS[operation.role]}</dd>
          </>
        )}
        {Object.entries(operation.payload).map(([field, value]) => (
          <div key={field} className="contents">
            <dt className="text-sm font-medium text-muted-foreground">Team {field}</dt>
            <dd className="wrap-anywhere whitespace-pre-wrap">
              {value === '' ? '(empty — clears description)' : value}
            </dd>
          </div>
        ))}
      </dl>
      {operation.kind === 'team_update' && (
        <p className="text-sm text-muted-foreground">
          Only the team fields listed above change. All omitted fields remain unchanged.
        </p>
      )}
      {sourcePlan && (
        <Button variant="outline" onClick={() => onOpen(sourcePlan)}>
          View source plan
        </Button>
      )}
    </div>
  );
}
