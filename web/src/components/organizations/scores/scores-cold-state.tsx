'use client';

import { isApiError } from '@/api';
import { EmptyState, LoadingRows } from '@/components/common';
import { Button } from '@/components/ui';

import { ReadError } from '../feedback';
import { ProcessingNotice, type ProcessingProgress } from '../sync';
import type { ScoreControls } from './state';

interface Props {
  login: string;
  controls: ScoreControls;
  processing: ProcessingProgress | null;
}

// What the page shows before any scores load: loading, not ready yet, or a read error.
export function ScoresColdState({ login, controls, processing }: Props) {
  const { daily, sync } = controls;
  if (daily.isPending) return <LoadingRows rows={5} columns={5} />;
  if (!daily.isError) return null;
  const notReady = isApiError(daily.error) && daily.error.code === 'scores_pending';
  if (notReady && processing) {
    return (
      <div className="space-y-4">
        <ProcessingNotice progress={processing} subject="scores" published={false} login={login} />
        <EmptyState
          pose="sleep"
          title="Scores aren't ready yet"
          description="We're still collecting activity."
          action={
            <Button
              variant="outline"
              disabled={daily.isFetching || sync.isFetching}
              onClick={() => {
                void daily.refetch();
                void sync.refetch();
              }}
            >
              Check progress again
            </Button>
          }
        />
      </div>
    );
  }
  return (
    <ReadError
      error={daily.error}
      subject="scores"
      org={login}
      retrying={daily.isFetching}
      onRetry={() => {
        void daily.refetch();
        if (notReady) void sync.refetch();
      }}
    />
  );
}
