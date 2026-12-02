import { useEffect, useState } from 'react';

import { Button, CheckboxField, StatusMessage } from '@/components/ui';
import { formatDateTime } from '@/utils';

import type { Operation } from '../data';
import { buildRequest, confirmLabel, describedFrozen, requiredAcknowledgment } from '../draft';
import { draftFromPlan } from '../draft/retry-draft';
import { usePlanActions } from './use-plan-actions';

interface Props {
  login: string;
  operation: Operation;
  onOpen: (id: string) => void;
  onCheckRecent: () => void;
}

export function PlanControls({ login, operation, onOpen, onCheckRecent }: Props) {
  const actions = usePlanActions(login, operation, onOpen);
  const [acknowledged, setAcknowledged] = useState(false);
  const [now, setNow] = useState(() => Date.now());
  const deadline = operation.plan_expires_at ? Date.parse(operation.plan_expires_at) : null;
  useEffect(() => {
    if (deadline === null) return;
    const timer = window.setTimeout(
      () => setNow(Date.now()),
      Math.min(Math.max(deadline - Date.now() + 1, 0), 2_147_483_647)
    );
    return () => window.clearTimeout(timer);
  }, [deadline]);
  const expired = actions.expired || (deadline !== null && deadline <= now);
  const draft = draftFromPlan(operation);
  const frozen = draft ? buildRequest(draft) : null;
  const acknowledgment = frozen ? requiredAcknowledgment(frozen) : null;
  const ready =
    operation.mode === 'plan' && operation.status === 'ready' && !operation.cancel_requested_at;
  const cancellable =
    ['queued', 'planning', 'ready', 'running'].includes(operation.status) &&
    !operation.cancel_requested_at;

  return (
    <div className="space-y-4">
      {operation.mode === 'plan' && operation.plan_expires_at && (
        <p>
          Plan expires{' '}
          <time dateTime={operation.plan_expires_at}>
            {formatDateTime(operation.plan_expires_at)}
          </time>
          .
        </p>
      )}
      {operation.cancel_requested_at && (
        <StatusMessage role="status">
          Cancellation requested. Any changes already applied remain applied.
        </StatusMessage>
      )}
      {actions.message && (
        <StatusMessage role="alert" tone="error">
          {actions.message}
        </StatusMessage>
      )}
      {actions.uncertain || actions.cancelUncertain ? (
        <div className="flex flex-wrap gap-3">
          <Button
            onClick={actions.cancelUncertain ? actions.cancel : actions.resend}
            disabled={actions.pending}
          >
            {actions.cancelUncertain ? 'Resend cancellation' : 'Resend the same request'}
          </Button>
          <Button variant="outline" onClick={onCheckRecent}>
            Check recent requests
          </Button>
        </div>
      ) : (
        <>
          {ready && expired && (
            <StatusMessage role="alert">
              This plan has expired. Create a new plan and review its fresh predictions; execution
              will never start automatically.
            </StatusMessage>
          )}
          {ready && !expired && frozen && (
            <>
              <p>
                Review every prediction below. This plan has made no GitHub changes. Confirming
                creates a separate execution receipt and rechecks current access.
              </p>
              {acknowledgment && (
                <CheckboxField
                  label={
                    acknowledgment === 'owner'
                      ? 'I acknowledge this changes complete organization Owner access.'
                      : acknowledgment === 'destructive'
                        ? 'I acknowledge the selected removal, cancellation, or deletion.'
                        : 'I acknowledge GitHub may invite people who are not members.'
                  }
                  checked={acknowledged}
                  onChange={event => setAcknowledged(event.target.checked)}
                />
              )}
              <Button
                onClick={actions.confirm}
                disabled={actions.pending || (!!acknowledgment && !acknowledged)}
              >
                Confirm execution: {confirmLabel(describedFrozen(frozen))}
              </Button>
            </>
          )}
          {ready && expired && frozen && (
            <Button onClick={actions.newPlan} disabled={actions.pending}>
              Create a new plan
            </Button>
          )}
          {cancellable && (
            <Button variant="outline" onClick={actions.cancel} disabled={actions.pending}>
              Cancel {operation.mode === 'plan' ? 'plan' : 'remaining work'}
            </Button>
          )}
        </>
      )}
      {actions.pending && (
        <StatusMessage role="status">Sending your explicit request…</StatusMessage>
      )}
    </div>
  );
}
