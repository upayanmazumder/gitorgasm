import { Button, LinkButton, StatusMessage } from '@/components/ui';

import type { Rejection } from '../data';
import { rejectionMessage } from '../data/rejection-copy';

type Register = (target: string) => (element: HTMLElement | null) => void;

interface RejectedProps {
  rejection: Rejection;
  org: string;
  register: Register;
}

export function RejectedAlert({ rejection, org, register }: RejectedProps) {
  const signIn = rejection === 'signed_out' || rejection === 'reauthenticate';
  return (
    <div tabIndex={-1} ref={register('enqueue-alert')} className="space-y-4">
      <StatusMessage role="alert" tone="error">
        {rejectionMessage(rejection, org)}
      </StatusMessage>
      {signIn && (
        <LinkButton href="/api/v1/auth/login" native>
          Sign in with GitHub
        </LinkButton>
      )}
    </div>
  );
}

interface UncertainProps {
  rateLimited: boolean;
  register: Register;
  onResend: () => void;
  onCheckRecent: () => void;
  onDiscard: () => void;
}

export function UncertainAlert({
  rateLimited,
  register,
  onResend,
  onCheckRecent,
  onDiscard,
}: UncertainProps) {
  return (
    <div role="alert" tabIndex={-1} ref={register('enqueue-alert')} className="space-y-4">
      <h3>Request status unknown</h3>
      <p>
        Gitorgasm did not confirm that it received this server plan request. The plan may exist, but
        planning makes no GitHub changes.
      </p>
      <p>
        Explicitly resend the same request with the same key to recover that plan without creating a
        second one.
      </p>
      {rateLimited && <p>GitHub limited requests. Wait a few minutes before you send it again.</p>}
      <p>
        Check recent requests before discarding. A new plan still requires a separate explicit
        confirmation before any execution.
      </p>
      <div className="flex flex-wrap gap-3">
        <Button onClick={onResend}>Send the same request again</Button>
        <Button variant="outline" onClick={onCheckRecent}>
          Check recent requests
        </Button>
        <Button variant="outline" onClick={onDiscard}>
          Discard and edit
        </Button>
      </div>
    </div>
  );
}
