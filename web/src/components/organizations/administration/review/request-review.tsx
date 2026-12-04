import { Notice } from '@/components/common';
import { Button } from '@/components/ui';

import { people, requiredAcknowledgment, type Frozen, type Phase } from '../draft';
import { CheckField } from '../editor/check-field';
import { RejectedAlert, UncertainAlert } from './enqueue-alert';
import { ReviewDetails } from './review-details';

type Register = (target: string) => (element: HTMLElement | null) => void;

function acknowledgmentLabel(request: Frozen, org: string) {
  const count = request.body.targets.length;
  const acknowledgment = requiredAcknowledgment(request);
  if (acknowledgment === 'destructive')
    return 'I understand this removes access or deletes what I picked.';
  if (acknowledgment === 'owner')
    return `I understand this changes full admin access to ${org} for ${people(count)}.`;
  return `I understand that GitHub may invite ${people(request.unconfirmed.length)} to ${org}.`;
}

interface Props {
  org: string;
  phase: Extract<Phase, { request: Frozen }>;
  register: Register;
  onAcknowledge: (value: boolean) => void;
  onConfirm: () => void;
  onEdit: () => void;
  onResend: () => void;
  onCheckRecent: () => void;
}

export function RequestReview({
  org,
  phase,
  register,
  onAcknowledge,
  onConfirm,
  onEdit,
  onResend,
  onCheckRecent,
}: Props) {
  const { request } = phase;
  const submitting = phase.name === 'submitting';

  return (
    <div className="space-y-6">
      <ReviewDetails org={org} request={request} />
      {phase.name === 'reviewing' && requiredAcknowledgment(request) && (
        <div className="space-y-2">
          <CheckField
            label={acknowledgmentLabel(request, org)}
            checked={phase.acknowledged}
            ref={register('ack')}
            onChange={onAcknowledge}
          />
          {phase.ackError && <Notice tone="error">Select the confirmation box to continue.</Notice>}
        </div>
      )}
      {phase.name === 'reviewing' && phase.rejection && (
        <RejectedAlert rejection={phase.rejection} org={org} register={register} />
      )}
      {phase.name === 'uncertain' && (
        <UncertainAlert
          rateLimited={phase.rateLimited}
          register={register}
          onResend={onResend}
          onCheckRecent={onCheckRecent}
          onDiscard={onEdit}
        />
      )}
      {submitting && <Notice tone="info">Creating the preview. Nothing changes on GitHub.</Notice>}
      {phase.name !== 'uncertain' && (
        <div className="flex flex-wrap justify-end gap-2 border-t pt-4">
          <Button variant="outline" onClick={onEdit} disabled={submitting}>
            Edit request
          </Button>
          <Button onClick={onConfirm} disabled={submitting}>
            Create preview
          </Button>
        </div>
      )}
    </div>
  );
}
