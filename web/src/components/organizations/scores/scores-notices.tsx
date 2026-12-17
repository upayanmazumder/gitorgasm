'use client';

import { Notice } from '@/components/common';
import { Button } from '@/components/ui';

import { errorMessage, type ScoreControls } from './state';

interface Props {
  controls: ScoreControls;
  provisional: boolean;
}

export function ScoresNotices({ controls, provisional }: Props) {
  const { owner, board, applied, waiting, exportError, retry } = controls;
  return (
    <>
      {provisional && <Notice live="off">Export waits for the final scores.</Notice>}
      {waiting && applied && (
        <Notice>Scores are updating. These filters apply when the new scores are ready.</Notice>
      )}
      {owner.isError && (
        <Notice
          action={
            <Button
              variant="outline"
              size="sm"
              onClick={() => void owner.refetch()}
              disabled={owner.isFetching}
            >
              Refresh status
            </Button>
          }
        >
          We couldn&apos;t check if you&apos;re an owner. You can still load and export views.
        </Notice>
      )}
      {applied && board.isError && !waiting && (
        <Notice
          tone="error"
          action={
            <Button variant="outline" size="sm" onClick={retry} disabled={board.isFetching}>
              Try again
            </Button>
          }
        >
          {errorMessage(board.error, "Couldn't calculate scores.")}
        </Notice>
      )}
      {exportError && <Notice tone="error">{exportError}</Notice>}
    </>
  );
}
