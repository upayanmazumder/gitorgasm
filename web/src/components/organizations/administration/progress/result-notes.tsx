import { Button, LinkButton } from '@/components/ui';
import { pluralize } from '@/utils/text';

import type { Operation } from '../data';
import { canRetryPeople, people } from '../draft';
import { countStatus } from './result-copy';

interface Props {
  operation: Operation;
  org: string;
  reviewAgainHelp: string | null;
  onReviewAgain: () => void;
}

export function ResultNotes({ operation, org, reviewAgainHelp, onReviewAgain }: Props) {
  if (operation.mode === 'plan') return null;
  const loginTargets = operation.results.every(result => result.target_kind === 'login');
  const retryable = canRetryPeople(operation);
  const resource = operation.results.some(result => result.target_kind === 'team')
    ? 'teams'
    : 'people';
  const unknown = countStatus(operation, 'unknown');
  const notAttempted = countStatus(operation, 'not_attempted');
  const invited =
    countStatus(operation, 'invited') > 0 ||
    (operation.kind === 'invite' && countStatus(operation, 'succeeded') > 0);
  return (
    <div className="max-w-prose space-y-4">
      {unknown > 0 && (
        <div className="space-y-2">
          <p>
            GitHub may have made {unknown} {unknown === 1 ? 'change' : 'changes'}, but Gitorgasm
            couldn&apos;t confirm {unknown === 1 ? 'it' : 'them'}. Check on GitHub before you try
            again.
          </p>
          <LinkButton
            href={`https://github.com/orgs/${encodeURIComponent(org)}/${resource}`}
            native
            variant="outline"
            size="sm"
            target="_blank"
            rel="noopener noreferrer"
          >
            Open {org} {resource} on GitHub
          </LinkButton>
        </div>
      )}
      {notAttempted > 0 && (
        <div className="space-y-2">
          <p>
            Gitorgasm didn&apos;t try{' '}
            {loginTargets
              ? people(notAttempted)
              : `${notAttempted} ${pluralize(notAttempted, 'target')}`}{' '}
            because the request stopped.
          </p>
          {retryable && (
            <Button
              variant="outline"
              size="sm"
              onClick={onReviewAgain}
              disabled={reviewAgainHelp !== null}
              aria-describedby={reviewAgainHelp === null ? undefined : 'people-review-again-help'}
            >
              Review again for {people(notAttempted)}
            </Button>
          )}
          {retryable && reviewAgainHelp !== null && (
            <p id="people-review-again-help" className="text-sm text-muted-foreground">
              {reviewAgainHelp}
            </p>
          )}
        </div>
      )}
      {invited && <p>Invited people join {org} after they accept on GitHub.</p>}
    </div>
  );
}
