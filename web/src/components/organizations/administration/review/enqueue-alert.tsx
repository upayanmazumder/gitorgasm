import { Notice } from '@/components/common';
import { Button, LinkButton } from '@/components/ui';
import { routes } from '@/lib/routes';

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
    <div tabIndex={-1} ref={register('enqueue-alert')} className="outline-none">
      <Notice
        tone="error"
        action={
          signIn && (
            <LinkButton href={routes.auth.login} native size="sm">
              Sign in again
            </LinkButton>
          )
        }
      >
        {rejectionMessage(rejection, org)}
      </Notice>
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
    <div role="alert" tabIndex={-1} ref={register('enqueue-alert')} className="outline-none">
      <Notice tone="warning" title="Request status unknown" live="off">
        <div className="space-y-2">
          <p>
            We didn&apos;t hear back after sending this. The preview may exist, but a preview
            changes nothing on GitHub.
          </p>
          <p>Send the same request again. It won&apos;t create a duplicate.</p>
          {rateLimited && <p>GitHub is limiting requests. Wait a few minutes first.</p>}
          <p>Check your requests before you discard this.</p>
          <div className="flex flex-wrap gap-2 pt-2">
            <Button size="sm" onClick={onResend}>
              Send the same request again
            </Button>
            <Button size="sm" variant="outline" onClick={onCheckRecent}>
              Check recent requests
            </Button>
            <Button size="sm" variant="outline" onClick={onDiscard}>
              Discard and edit
            </Button>
          </div>
        </div>
      </Notice>
    </div>
  );
}
