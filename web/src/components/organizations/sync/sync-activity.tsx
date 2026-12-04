import { Notice } from '@/components/common';

import { contributionWorkPending, processingProgress } from './processing';
import { ProcessingNotice } from './processing-notice';
import type { SyncStatus } from './schemas';
import { scoringNote, syncErrorReason } from './sync-copy';
import { peopleSyncPending } from './use-sync-status';

// Work in progress and failures, below the summary. Only queue work speaks in the live region.
export function SyncActivity({ status }: { status: SyncStatus }) {
  const progress = processingProgress(status);
  const published = status.scoring.scored_generation > 0;
  const note = progress ? null : scoringNote(status, contributionWorkPending(status));
  // A new People run supersedes the last run's error.
  const peopleError = peopleSyncPending(status.people) ? null : status.people.last_error_code;

  return (
    <div className="space-y-4 empty:hidden">
      {status.error && (
        <Notice tone="error" title="Repository sync failed">
          {syncErrorReason[status.error]} The last synced data is still shown.
        </Notice>
      )}
      {peopleError && (
        <Notice tone="warning" title="People sync failed" live="off">
          GitHub reported: {peopleError.replaceAll('_', ' ')}.
        </Notice>
      )}
      {progress ? (
        <ProcessingNotice
          progress={progress}
          subject="scores"
          published={published}
          previousFailure={status.scoring.ingestion_failed}
        />
      ) : (
        status.scoring.ingestion_failed && (
          <Notice tone="error">
            {published
              ? 'Collecting activity failed. The last ready scores are still shown.'
              : 'Collecting activity failed. No scores are ready yet.'}
          </Notice>
        )
      )}
      {note && <p className="text-sm text-muted-foreground">{note}</p>}
    </div>
  );
}
