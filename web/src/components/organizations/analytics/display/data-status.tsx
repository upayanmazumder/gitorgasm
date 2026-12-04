import { Notice, Timestamp } from '@/components/common';

import { ProcessingNotice, type ProcessingProgress } from '../../sync';
import type { AnalyticsState } from '../data';

interface Props {
  login?: string;
  state: AnalyticsState;
  // Queue work from the sync status. It wins over the stored flags, which can be historical.
  processing?: ProcessingProgress | null;
}

type Tone = 'info' | 'success' | 'warning' | 'error';

function storedStatus(state: AnalyticsState, ready: boolean): { tone: Tone; text: string } {
  if (state.ingestion_failed) {
    return ready
      ? {
          tone: 'warning',
          text: 'The last activity collection failed. Showing the last ready activity.',
        }
      : { tone: 'error', text: 'Collecting activity failed. No activity is ready yet.' };
  }
  if (!ready)
    return { tone: 'info', text: 'No activity is ready yet. It shows up after the first sync.' };
  if (state.pending)
    return { tone: 'info', text: 'An update is on the way. Showing the last ready activity.' };
  if (!state.last_ingested_at) {
    return {
      tone: 'info',
      text: 'Showing ready activity. Some repositories may not be collected yet.',
    };
  }
  return state.fresh
    ? { tone: 'success', text: 'Activity is up to date.' }
    : { tone: 'warning', text: 'Activity may be out of date. Showing the last ready activity.' };
}

export function DataStatus({ login, state, processing }: Props) {
  const ready = state.data_as_of !== null || state.last_ingested_at !== null;
  const stored = storedStatus(state, ready);

  return (
    <div className="space-y-2">
      {processing ? (
        <ProcessingNotice
          progress={processing}
          subject="activity"
          published={ready}
          previousFailure={state.ingestion_failed}
          login={login}
        />
      ) : (
        // A stored state is not a new event, so even failures announce politely.
        <Notice tone={stored.tone} live="polite">
          {stored.text}
        </Notice>
      )}
      {state.data_as_of && (
        <p className="text-sm text-muted-foreground">
          Updated <Timestamp value={state.data_as_of} />
        </p>
      )}
    </div>
  );
}
