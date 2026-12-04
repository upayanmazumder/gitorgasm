'use client';

import { useEffect, useState } from 'react';

import { Notice, Timestamp } from '@/components/common';
import { Button } from '@/components/ui';

import type { Operation } from '../data';
import { buildRequest, requiredAcknowledgment } from '../draft';
import { draftFromPlan } from '../draft/retry-draft';
import { AcknowledgeField } from './acknowledge-field';
import { usePlanActions } from './use-plan-actions';

interface Props {
  login: string;
  operation: Operation;
  onOpen: (id: string) => void;
  onCheckRecent: () => void;
}

function useExpired(expiresAt: string | null, flagged: boolean) {
  const [now, setNow] = useState(() => Date.now());
  const deadline = expiresAt ? Date.parse(expiresAt) : null;
  useEffect(() => {
    if (deadline === null) return;
    const timer = window.setTimeout(
      () => setNow(Date.now()),
      Math.min(Math.max(deadline - Date.now() + 1, 0), 2_147_483_647)
    );
    return () => window.clearTimeout(timer);
  }, [deadline]);
  return flagged || (deadline !== null && deadline <= now);
}

export function PlanControls({ login, operation, onOpen, onCheckRecent }: Props) {
  const actions = usePlanActions(login, operation, onOpen);
  const [acknowledged, setAcknowledged] = useState(false);
  const expired = useExpired(operation.plan_expires_at, actions.expired);
  const draft = draftFromPlan(operation);
  const frozen = draft ? buildRequest(draft) : null;
  const acknowledgment = frozen ? requiredAcknowledgment(frozen) : null;
  const ready =
    operation.mode === 'plan' && operation.status === 'ready' && !operation.cancel_requested_at;
  const cancellable =
    ['queued', 'planning', 'ready', 'running'].includes(operation.status) &&
    !operation.cancel_requested_at;
  const uncertain = actions.uncertain || actions.cancelUncertain;

  return (
    <div className="space-y-4">
      {operation.mode === 'plan' && operation.plan_expires_at && !expired && (
        <p>
          Preview expires <Timestamp value={operation.plan_expires_at} mode="relative" />.
        </p>
      )}
      {operation.cancel_requested_at && (
        <Notice>Cancel requested. Changes already applied stay applied.</Notice>
      )}
      {actions.message && <Notice tone="error">{actions.message}</Notice>}
      {uncertain ? (
        <div className="flex flex-wrap gap-3">
          <Button
            onClick={actions.cancelUncertain ? actions.cancel : actions.resend}
            disabled={actions.pending}
          >
            {actions.cancelUncertain ? 'Send the cancel again' : 'Send the same request again'}
          </Button>
          <Button variant="outline" onClick={onCheckRecent}>
            Check requests
          </Button>
        </div>
      ) : (
        <>
          {ready && expired && (
            <Notice tone="warning" live="assertive">
              This preview expired. Create a new one and check it. Nothing is applied on its own.
            </Notice>
          )}
          {ready && !expired && frozen && (
            <>
              <p>This preview changed nothing on GitHub. Applying it checks your access again.</p>
              {acknowledgment && (
                <AcknowledgeField
                  kind={acknowledgment}
                  checked={acknowledged}
                  onChange={setAcknowledged}
                />
              )}
              <Button
                variant={acknowledgment === 'destructive' ? 'destructive' : 'default'}
                onClick={actions.confirm}
                disabled={actions.pending || (!!acknowledgment && !acknowledged)}
              >
                Apply changes
              </Button>
            </>
          )}
          {ready && expired && frozen && (
            <Button onClick={actions.newPlan} disabled={actions.pending}>
              Create a new preview
            </Button>
          )}
          {cancellable && (
            <Button variant="outline" onClick={actions.cancel} disabled={actions.pending}>
              {operation.mode === 'plan' ? 'Cancel preview' : 'Cancel remaining work'}
            </Button>
          )}
        </>
      )}
      {actions.pending && <Notice>Sending your request…</Notice>}
    </div>
  );
}
