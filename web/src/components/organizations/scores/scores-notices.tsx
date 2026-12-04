'use client';

import { Notice } from '@/components/common';
import { Button } from '@/components/ui';

import { errorMessage, type ScoreControls } from './state';

interface Props {
  controls: ScoreControls;
  provisional: boolean;
}

export function ScoresNotices({ controls, provisional }: Props) {
  const { owner, calculate, exportError } = controls;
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
              Check again
            </Button>
          }
        >
          We couldn&apos;t check if you&apos;re an owner. You can still load and export views.
        </Notice>
      )}
      {calculate.isError && (
        <Notice tone="error">
          {errorMessage(
            calculate.error,
            "Couldn't calculate scores. Choose Show scores to try again."
          )}
        </Notice>
      )}
      {exportError && <Notice tone="error">{exportError}</Notice>}
    </>
  );
}
