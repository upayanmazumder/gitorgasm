import { useState } from 'react';

import { Button, Field, NativeSelect, panelVariants, StatusMessage } from '@/components/ui';

import {
  ActiveRepositories,
  ProcessingNotice,
  provisionalScores,
  type ProcessingProgress,
} from '../../sync';
import type { ScoreResult, ScoreView } from '../data';
import { ScoreBoard } from './score-board';

interface Props {
  login: string;
  result: ScoreResult;
  // Outstanding or failed queue work that explains why these scores may change.
  processing: ProcessingProgress | null;
  stale: boolean;
  pending: boolean;
  exporting: boolean;
  exportBlocked?: boolean;
  onExport: (view: ScoreView) => void;
  onReset: () => void;
}

export function ScoreResults({
  login,
  result,
  processing,
  stale,
  pending,
  exporting,
  exportBlocked = result.provisional === true,
  onExport,
  onReset,
}: Props) {
  const [view, setView] = useState<ScoreView>('contributors');
  const provisional = result.provisional === true;
  const tone =
    result.fresh && !stale && !provisional
      ? 'success'
      : result.state.ingestion_failed
        ? 'error'
        : 'neutral';
  const title =
    view === 'contributors' ? 'Contributors' : view === 'repositories' ? 'Repositories' : 'Teams';
  return (
    <section
      className={panelVariants({ className: 'min-w-0 space-y-6' })}
      aria-labelledby="score-results-heading"
    >
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <h2 id="score-results-heading">Score results</h2>
        {provisional && (
          <span className="rounded-control border border-input px-2 text-sm">Provisional</span>
        )}
      </div>
      {processing && !pending && !stale ? (
        <ProcessingNotice
          progress={processing}
          subject="scores"
          published
          previousFailure={result.state.ingestion_failed}
          provisional={provisional}
          login={login}
        />
      ) : (
        <div className="space-y-2">
          <StatusMessage role="status" tone={tone}>
            {[
              pending
                ? 'Calculating new scores. Previous results remain visible.'
                : stale
                  ? 'These custom results use an earlier scoring generation. Choose Show scores to update this view.'
                  : provisional
                    ? provisionalScores
                    : result.fresh
                      ? 'Scores are current.'
                      : result.state.ingestion_failed
                        ? 'The last update failed. These scores may be old.'
                        : 'Scores may be old. The latest update is not complete.',
              (pending || stale) && provisional ? provisionalScores : null,
            ]
              .filter(Boolean)
              .join(' ')}
          </StatusMessage>
          {processing && <ActiveRepositories repositories={processing.activeRepositories} />}
        </div>
      )}
      {result.state.data_as_of && result.state.generation === result.state.scored_generation && (
        <p className="text-sm text-muted-foreground">
          Data through {new Date(result.state.data_as_of).toUTCString()}
        </p>
      )}
      <div className="flex flex-wrap items-end gap-3">
        <Field label="Score table">
          <NativeSelect
            value={view}
            onChange={event => {
              const selected = event.target.value;
              if (
                selected === 'contributors' ||
                selected === 'repositories' ||
                selected === 'teams'
              )
                setView(selected);
            }}
          >
            <option value="contributors">Contributors</option>
            <option value="repositories">Repositories</option>
            <option value="teams">Teams</option>
          </NativeSelect>
        </Field>
        <Button
          type="button"
          variant="outline"
          onClick={() => onExport(view)}
          disabled={exporting || exportBlocked}
        >
          {exporting ? 'Exporting CSV…' : 'Export CSV'}
        </Button>
        <Button type="button" variant="outline" onClick={onReset} disabled={pending}>
          Use default scores
        </Button>
      </div>
      <p className="text-sm text-muted-foreground">
        {exportBlocked
          ? 'CSV export needs a final score snapshot.'
          : 'CSV is calculated on the server for the selected table using the current form options.'}
      </p>
      <ScoreBoard login={login} title={title} rows={result.data[view]} />
    </section>
  );
}
