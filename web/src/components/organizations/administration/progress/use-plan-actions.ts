import { useRef, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';

import { isApiError } from '@/api';

import {
  accessKeys,
  classifyEnqueueError,
  operationDetailKey,
  operationKeys,
  useEnqueueOperation,
  type Operation,
} from '../data';
import { rejectionMessage } from '../data/rejection-copy';
import { useOperationActions } from '../data/use-operation-actions';
import { buildRequest, draftFromPlan } from '../draft';

interface Attempt {
  kind: 'confirm' | 'plan';
  key: string;
}

export function usePlanActions(login: string, operation: Operation, onOpen: (id: string) => void) {
  const client = useQueryClient();
  const actions = useOperationActions(login);
  const enqueue = useEnqueueOperation(login);
  const inFlight = useRef(false);
  const [attempt, setAttempt] = useState<Attempt | null>(null);
  const [uncertain, setUncertain] = useState(false);
  const [message, setMessage] = useState<string | null>(null);
  const [cancelUncertain, setCancelUncertain] = useState(false);
  const [expired, setExpired] = useState(false);

  function received(receipt: Operation) {
    setAttempt(null);
    setUncertain(false);
    setCancelUncertain(false);
    setMessage(null);
    client.setQueryData(operationDetailKey(login, receipt.id), receipt);
    void client.invalidateQueries({ queryKey: operationKeys.list({ login }) });
    onOpen(receipt.id);
  }

  function rejected(error: unknown) {
    if (isApiError(error) && error.code === 'plan_expired') setExpired(true);
    const failure = classifyEnqueueError(error);
    if (failure.kind === 'rejected' && failure.rejection === 'access_changed') {
      void client.invalidateQueries({ queryKey: accessKeys.detail(login) });
    }
    if (failure.kind === 'uncertain') {
      setUncertain(true);
      setMessage(
        'The response is uncertain. Do not create another execution. Check recent requests or explicitly resend the same request with the same key.'
      );
    } else {
      setAttempt(null);
      setMessage(
        isApiError(error) && error.code === 'plan_expired'
          ? 'This plan has expired. Create a new plan and review its fresh predictions.'
          : rejectionMessage(failure.rejection, login)
      );
    }
  }

  function send(next: Attempt) {
    if (inFlight.current) return;
    if (next.kind === 'plan') {
      const draft = draftFromPlan(operation);
      if (!draft) return;
      inFlight.current = true;
      setAttempt(next);
      setUncertain(false);
      setMessage(null);
      enqueue.mutate(
        { body: buildRequest(draft).body, idempotencyKey: next.key },
        {
          onSuccess: received,
          onError: rejected,
          onSettled: () => {
            inFlight.current = false;
          },
        }
      );
      return;
    }
    inFlight.current = true;
    setAttempt(next);
    setUncertain(false);
    setMessage(null);
    actions.confirm.mutate(
      { id: operation.id, idempotencyKey: next.key },
      {
        onSuccess: received,
        onError: rejected,
        onSettled: () => {
          inFlight.current = false;
        },
      }
    );
  }

  function cancel() {
    if (inFlight.current) return;
    inFlight.current = true;
    setMessage(null);
    actions.cancel.mutate(operation.id, {
      onSuccess: received,
      onError: error => {
        const failure = classifyEnqueueError(error);
        setCancelUncertain(failure.kind === 'uncertain');
        if (failure.kind === 'rejected' && failure.rejection === 'access_changed') {
          void client.invalidateQueries({ queryKey: accessKeys.detail(login) });
        }
        setMessage(
          failure.kind === 'uncertain'
            ? 'Cancellation was not confirmed. Check progress before trying again.'
            : 'Cancellation was rejected. Check current progress before another action.'
        );
      },
      onSettled: () => {
        inFlight.current = false;
      },
    });
  }
  return {
    pending: actions.confirm.isPending || actions.cancel.isPending || enqueue.isPending,
    message,
    uncertain,
    cancelUncertain,
    expired,
    confirm: () => send({ kind: 'confirm', key: crypto.randomUUID() }),
    newPlan: () => send({ kind: 'plan', key: crypto.randomUUID() }),
    resend: () => {
      if (attempt && uncertain) send(attempt);
    },
    cancel,
  };
}
