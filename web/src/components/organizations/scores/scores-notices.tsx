'use client';

import { Notice } from '@/components/common';
import { Button } from '@/components/ui';

import { errorMessage, type ScoreControls } from './state';

interface Props {
  controls: ScoreControls;
  provisional: boolean;
}

export function ScoresNotices({ controls, provisional }: Props) {
  const { owner, board, applied, exportError } = controls;
  return (
    <>
      {provisional && (
        <Notice live="off">Filters and export unlock when final scores are ready.</Notice>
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
      {applied && board.isError && (
        <Notice tone="error">
          {errorMessage(board.error, "Couldn't calculate scores. Choose Apply to try again.")}
        </Notice>
      )}
      {exportError && <Notice tone="error">{exportError}</Notice>}
    </>
  );
}
