import { Notice, Timestamp, Working } from '@/components/common';
import { LinkButton } from '@/components/ui';
import { routes } from '@/lib/routes';

import { ActiveRepositories } from './active-repositories';
import type { ProcessingProgress, ProcessingSubject } from './processing';
import { processingMessage } from './processing-message';

interface Props {
  progress: ProcessingProgress;
  subject: ProcessingSubject;
  // Ready data of this subject exists and stays visible.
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
  const message = processingMessage(progress, { subject, published, previousFailure, provisional });

  if (progress.terminal) {
    return (
      <Notice
        tone="error"
        action={
          login && (
            <LinkButton href={routes.org(login).repositories} variant="outline" size="sm">
              Check sync status
            </LinkButton>
          )
        }
      >
        {message.text}
      </Notice>
    );
  }

  return (
    <Working
      title={message.text}
      description={
        message.at && (
          <>
            Next try <Timestamp value={message.at} />.
          </>
        )
      }
      progress={
        progress.coverage
          ? { done: progress.coverage.completed, total: progress.coverage.total }
          : undefined
      }
    >
      <ActiveRepositories repositories={progress.activeRepositories} />
    </Working>
  );
}
