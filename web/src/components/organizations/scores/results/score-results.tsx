'use client';

import { RotateCcw } from 'lucide-react';

import { Notice, StatusLabel, Timestamp } from '@/components/common';
import { Button } from '@/components/ui';

import { ActiveRepositories, ProcessingNotice, type ProcessingProgress } from '../../sync';
import type { ScoreResult } from '../data';
import { resultsBadge, resultsMessage } from './results-status';
import { ScoreTabs } from './score-tabs';
import type { BoardControls } from './types';

interface Props {
  login: string;
  result: ScoreResult;
  // Outstanding or failed queue work that explains why these scores may change.
  processing: ProcessingProgress | null;
  stale: boolean;
  pending: boolean;
  board: BoardControls;
  onReset: () => void;
}

export function ScoreResults(props: Props) {
  const { login, result, processing, stale, pending, board, onReset } = props;
  const badge = resultsBadge({ result, stale, pending });
  const message = resultsMessage({ result, stale, pending });
  const { data_as_of: asOf, generation, scored_generation: scored } = result.state;
  return (
    <section aria-label="Score results" className="min-w-0 space-y-4">
      <div className="flex flex-wrap items-center gap-3">
        <StatusLabel tone={badge.tone}>{badge.label}</StatusLabel>
        {asOf && generation === scored && (
          <span className="text-sm text-muted-foreground">
            Data up to <Timestamp value={asOf} mode="datetime" />
          </span>
        )}
        <Button variant="ghost" size="sm" className="ml-auto" onClick={onReset} disabled={pending}>
          <RotateCcw aria-hidden="true" />
          Reset
        </Button>
      </div>
      {processing && !pending ? (
        <ProcessingNotice
          progress={processing}
          subject="scores"
          published
          previousFailure={result.state.ingestion_failed}
          provisional={result.provisional === true}
          login={login}
        />
      ) : (
        <>
          {message && (
            <Notice tone={result.state.ingestion_failed && !pending ? 'warning' : 'info'}>
              {message}
            </Notice>
          )}
          {processing && <ActiveRepositories repositories={processing.activeRepositories} />}
        </>
      )}
      <ScoreTabs login={login} result={result} controls={board} />
    </section>
  );
}
