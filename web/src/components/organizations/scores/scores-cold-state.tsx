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
  const { board, sync, applied } = controls;
  if (board.isPending) return <LoadingRows rows={5} columns={5} />;
  // A failed custom query reports through the notices and keeps the filters usable.
  if (!board.isError || applied) return null;
  const notReady = isApiError(board.error) && board.error.code === 'scores_pending';
  if (notReady && processing) {
    return (
      <div className="space-y-4">
        <ProcessingNotice progress={processing} subject="scores" published={false} login={login} />
        <EmptyState
          pose="sleep"
          title="Scores aren't ready yet"
          description="We're still collecting activity."
          compact
          action={
            <Button
              variant="outline"
              disabled={board.isFetching || sync.isFetching}
              onClick={() => {
                void board.refetch();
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
      error={board.error}
      subject="scores"
      org={login}
      retrying={board.isFetching}
      onRetry={() => {
        void board.refetch();
        if (notReady) void sync.refetch();
      }}
    />
  );
}
