import { StatusMessage } from '@/components/ui';

import type { AnalyticsState } from '../data';

interface Props {
  state: AnalyticsState;
}

export function DataStatus({ state }: Props) {
  const message = state.ingestion_failed
    ? state.last_ingested_at
      ? 'The last ingestion failed. Previously published activity remains visible.'
      : 'Contribution ingestion failed. No activity has been published yet.'
    : !state.last_ingested_at
      ? 'Activity has not been ingested yet. Counts will appear after the first completed ingestion.'
      : state.pending
        ? 'An update is pending. Showing previously published activity.'
        : state.fresh
          ? 'Activity is up to date.'
          : 'Activity may be out of date. Showing the last published activity.';

  return (
    <div className="space-y-2">
      <StatusMessage role="status" tone={state.ingestion_failed ? 'error' : 'neutral'}>
        {message}
      </StatusMessage>
      {state.data_as_of && (
        <p className="text-sm text-muted-foreground">
          Data as of {new Date(state.data_as_of).toISOString()} (UTC).
        </p>
      )}
    </div>
  );
}
