import { StatusMessage } from '@/components/ui';

import { ProcessingNotice, type ProcessingProgress } from '../../sync';
import type { AnalyticsState } from '../data';

interface Props {
  login?: string;
  state: AnalyticsState;
  // Queue work from the sync status. It wins over the stored flags, which can be historical.
  processing?: ProcessingProgress | null;
}

export function DataStatus({ login, state, processing }: Props) {
  const published = state.data_as_of !== null || state.last_ingested_at !== null;
  const message = state.ingestion_failed
    ? published
      ? 'The last ingestion failed. Previously published activity remains visible.'
      : 'Contribution ingestion failed. No activity has been published yet.'
    : !published
      ? 'Activity has not been ingested yet. Counts will appear after the first completed ingestion.'
      : state.pending
        ? 'An update is pending. Showing previously published activity.'
        : !state.last_ingested_at
          ? 'Showing published activity. Full organization coverage is not confirmed.'
          : state.fresh
            ? 'Activity is up to date.'
            : 'Activity may be out of date. Showing the last published activity.';

  return (
    <div className="space-y-2">
      {processing ? (
        <ProcessingNotice
          progress={processing}
          subject="activity"
          published={published}
          previousFailure={state.ingestion_failed}
          login={login}
        />
      ) : (
        <StatusMessage role="status" tone={state.ingestion_failed ? 'error' : 'neutral'}>
          {message}
        </StatusMessage>
      )}
      {state.data_as_of && (
        <p className="text-sm text-muted-foreground">
          Data as of {new Date(state.data_as_of).toISOString()} (UTC).
        </p>
      )}
    </div>
  );
}
