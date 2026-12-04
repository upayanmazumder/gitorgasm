import { normalizeInstant } from '@/utils/time';

import type { ActiveRepository, Processing, SyncStatus } from './schemas';

export type Stage = 'ingestion' | 'scoring';
type StageState = Processing['ingestion']['state'];
export type OutstandingState = Exclude<StageState, 'idle' | 'complete'>;

export interface ProcessingProgress {
  stage: Stage;
  state: OutstandingState;
  // A not-before time for the next attempt. It never says when work finishes.
  retryAt: string | null;
  // Handled repositories include skipped ones. Only the ingestion stage owns this run.
  coverage: { completed: number; total: number } | null;
  // Checkpointed ingestion detail, at most 8, in server order. Empty unless ingestion is working.
  activeRepositories: ActiveRepository[];
  // Failed work has stopped: nothing will change until someone starts a new run.
  terminal: boolean;
}

export type ProcessingSubject = 'scores' | 'activity';

const working: Record<StageState, boolean> = {
  idle: false,
  queued: true,
  running: true,
  retrying: true,
  recovering: true,
  failed: false,
  complete: false,
};

export function processingActive(processing: Processing): boolean {
  return working[processing.ingestion.state] || working[processing.scoring.state];
}

// Servers without `processing` fall back to the older generation counters.
export function contributionWorkPending(status: SyncStatus): boolean {
  if (status.processing) return processingActive(status.processing);
  return (
    status.scoring.pending_work || status.scoring.generation > status.scoring.scored_generation
  );
}

const MAX_ACTIVE_REPOSITORIES = 8;

function outstanding(
  stage: Stage,
  entry: Processing['ingestion'],
  processing: Processing
): ProcessingProgress | null {
  if (entry.state === 'idle' || entry.state === 'complete') return null;
  const waiting =
    entry.state === 'queued' || entry.state === 'retrying' || entry.state === 'recovering';
  const ingestion = stage === 'ingestion';
  const { repositories } = processing;
  return {
    stage,
    state: entry.state,
    retryAt: waiting && entry.retry_at ? normalizeInstant(entry.retry_at) : null,
    coverage:
      ingestion && repositories
        ? {
            completed: Math.min(repositories.completed, repositories.total),
            total: repositories.total,
          }
        : null,
    // Stopped work has no current repository, and scoring is past collection.
    activeRepositories:
      ingestion && entry.state !== 'failed'
        ? (processing.active_repositories ?? []).slice(0, MAX_ACTIVE_REPOSITORIES).map(active => ({
            ...active,
            checkpoint_at: active.checkpoint_at ? normalizeInstant(active.checkpoint_at) : null,
          }))
        : [],
    terminal: entry.state === 'failed',
  };
}

// Ingestion feeds scoring, so it explains the wait first.
export function processingProgress(status: SyncStatus | undefined): ProcessingProgress | null {
  const processing = status?.processing;
  if (!processing) return null;
  return (
    outstanding('ingestion', processing.ingestion, processing) ??
    outstanding('scoring', processing.scoring, processing)
  );
}
