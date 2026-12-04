import { LinkButton, StatusMessage } from '@/components/ui';

import { ActiveRepositories } from './active-repositories';
import {
  coverageMessage,
  processingMessage,
  type ProcessingProgress,
  type ProcessingSubject,
} from './processing';

interface Props {
  progress: ProcessingProgress;
  subject: ProcessingSubject;
  // Published data of this subject exists and stays visible.
  published: boolean;
  previousFailure?: boolean;
  provisional?: boolean;
  // Set outside the Repositories page: stopped work then links to its Sync now control.
  login?: string;
}

export function ProcessingNotice({
  progress,
  subject,
  published,
  previousFailure,
  provisional,
  login,
}: Props) {
  return (
    <div className="space-y-2">
      <StatusMessage role="status" tone={progress.terminal ? 'error' : 'neutral'}>
        {processingMessage(progress, { subject, published, previousFailure, provisional })}
      </StatusMessage>
      {progress.coverage && (
        <p className="text-sm text-muted-foreground">{coverageMessage(progress.coverage)}</p>
      )}
      <ActiveRepositories repositories={progress.activeRepositories} />
      {progress.terminal && login && (
        <LinkButton
          href={`/organizations/${encodeURIComponent(login)}/repositories`}
          variant="outline"
        >
          Review sync status
        </LinkButton>
      )}
    </div>
  );
}
