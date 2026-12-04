'use client';

import { RotateCcw } from 'lucide-react';

import { Notice, StatusBadge, Timestamp } from '@/components/common';
import { Button, Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui';

import { ActiveRepositories, ProcessingNotice, type ProcessingProgress } from '../../sync';
import type { ScoreResult, ScoreView } from '../data';
import { resultsBadge, resultsMessage } from './results-status';
import { ScoreBoard } from './score-board';

const VIEWS: { value: ScoreView; label: string }[] = [
  { value: 'contributors', label: 'Contributors' },
  { value: 'repositories', label: 'Repositories' },
  { value: 'teams', label: 'Teams' },
];

interface Props {
  login: string;
  result: ScoreResult;
  // Outstanding or failed queue work that explains why these scores may change.
  processing: ProcessingProgress | null;
  stale: boolean;
  pending: boolean;
  view: ScoreView;
  onViewChange: (view: ScoreView) => void;
  onReset: () => void;
}

export function ScoreResults(props: Props) {
  const { login, result, processing, stale, pending, view, onViewChange, onReset } = props;
  const badge = resultsBadge({ result, stale, pending });
  const message = resultsMessage({ result, stale, pending });
  const { data_as_of: asOf, generation, scored_generation: scored } = result.state;
  return (
    <section aria-label="Score results" className="min-w-0 space-y-4">
      <div className="flex flex-wrap items-center gap-3">
        <StatusBadge tone={badge.tone}>{badge.label}</StatusBadge>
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
      {processing && !pending && !stale ? (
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
      <Tabs
        value={view}
        onValueChange={next => onViewChange(VIEWS.find(v => v.value === next)?.value ?? view)}
      >
        <TabsList>
          {VIEWS.map(item => (
            <TabsTrigger key={item.value} value={item.value}>
              {item.label}
            </TabsTrigger>
          ))}
        </TabsList>
        {VIEWS.map(item => (
          <TabsContent key={item.value} value={item.value} className="pt-2">
            <ScoreBoard login={login} view={item.value} rows={result.data[item.value]} />
          </TabsContent>
        ))}
      </Tabs>
    </section>
  );
}
