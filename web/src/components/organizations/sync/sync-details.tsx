import { StatusMessage } from '@/components/ui';

import { contributionWorkPending, processingProgress } from './processing';
import { ProcessingNotice } from './processing-notice';
import type { SyncStatus } from './schemas';
import { peopleSyncPending } from './use-sync-status';

interface Props {
  status: SyncStatus;
}

function utcTimestamp(value: string | null, fallback = 'Never') {
  return value ? new Date(value).toISOString() : fallback;
}

export function SyncDetails({ status }: Props) {
  const peoplePending = peopleSyncPending(status.people);
  const scoringPending = contributionWorkPending(status);
  const progress = processingProgress(status);
  return (
    <div className="space-y-6">
      <div className="space-y-2">
        <h3>Repository metadata</h3>
        <p>
          State: {status.state}. Repositories seen: {status.repositories_seen}.
        </p>
        <p className="text-sm text-muted-foreground">
          Last successful sync (UTC): {utcTimestamp(status.succeeded_at)}
        </p>
        <dl className="grid gap-2 text-sm md:grid-cols-2">
          <div>
            <dt>Requested (UTC)</dt>
            <dd>{utcTimestamp(status.requested_at)}</dd>
          </div>
          <div>
            <dt>Started (UTC)</dt>
            <dd>{utcTimestamp(status.started_at)}</dd>
          </div>
          <div>
            <dt>Finished (UTC)</dt>
            <dd>{utcTimestamp(status.finished_at)}</dd>
          </div>
        </dl>
        {status.error && (
          <StatusMessage role="alert" tone="error">
            Metadata sync failed: {status.error.replaceAll('_', ' ')}. Last successful metadata
            remains available.
          </StatusMessage>
        )}
      </div>
      <div className="space-y-2">
        <h3>People directory</h3>
        <p>
          {peoplePending
            ? 'Directory sync is running.'
            : status.people.last_error_code
              ? `Directory sync failed: ${status.people.last_error_code.replaceAll('_', ' ')}.`
              : status.people.last_succeeded_at
                ? 'Directory sync succeeded.'
                : 'People directory has not been synced.'}
        </p>
        <p className="text-sm text-muted-foreground">
          Last successful directory sync (UTC): {utcTimestamp(status.people.last_succeeded_at)}
        </p>
        <p className="text-sm text-muted-foreground">
          Started (UTC): {utcTimestamp(status.people.last_started_at)}. Finished (UTC):{' '}
          {utcTimestamp(status.people.last_finished_at)}.
        </p>
      </div>
      <div className="space-y-2">
        <h3>Contribution ingestion and scoring</h3>
        {progress ? (
          <ProcessingNotice
            progress={progress}
            subject="scores"
            published={status.scoring.scored_generation > 0}
            previousFailure={status.scoring.ingestion_failed}
          />
        ) : status.scoring.ingestion_failed ? (
          <StatusMessage role="alert" tone="error">
            {status.scoring.scored_generation > 0
              ? 'Contribution ingestion failed. Previously published scores remain available.'
              : 'Contribution ingestion failed. No scores have been published yet.'}
          </StatusMessage>
        ) : null}
        {!progress && (
          <p>
            {scoringPending
              ? 'Contribution ingestion or scoring is pending.'
              : status.scoring.input_version < 2
                ? 'Contribution inputs have not been fully ingested. Repository metadata alone does not create activity scores.'
                : status.scoring.last_scored_at
                  ? 'No contribution or scoring work is pending.'
                  : 'Scores have not been published yet.'}
          </p>
        )}
        <p className="text-sm text-muted-foreground">
          Generation: {status.scoring.generation}. Scored generation:{' '}
          {status.scoring.scored_generation}. Input version: {status.scoring.input_version}.
        </p>
        <p className="text-sm text-muted-foreground">
          Last ingested (UTC): {utcTimestamp(status.scoring.last_ingested_at)}. Last scored (UTC):{' '}
          {utcTimestamp(status.scoring.last_scored_at)}.
        </p>
        <p className="text-sm text-muted-foreground">
          Latest published data boundary (UTC):{' '}
          {utcTimestamp(status.scoring.data_as_of, 'Not published')}. This is not a
          whole-organization coverage guarantee.
        </p>
      </div>
    </div>
  );
}
