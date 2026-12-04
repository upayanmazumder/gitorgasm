import type { ActiveRepository, Processing, SyncStatus } from './schemas';

type Stage = 'ingestion' | 'scoring';
type StageState = Processing['ingestion']['state'];
type OutstandingState = Exclude<StageState, 'idle' | 'complete'>;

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
    retryAt: waiting && entry.retry_at ? new Date(entry.retry_at).toISOString() : null,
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
            checkpoint_at: active.checkpoint_at
              ? new Date(active.checkpoint_at).toISOString()
              : null,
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

const headline: Record<Stage, Record<OutstandingState, string>> = {
  ingestion: {
    queued: 'Contribution ingestion is queued.',
    running: 'Contribution ingestion is running.',
    retrying: 'Contribution ingestion hit a temporary problem and will retry.',
    recovering: 'Contribution ingestion is recovering from an interruption.',
    failed: 'Contribution ingestion stopped after a failure.',
  },
  scoring: {
    queued: 'Scoring is queued.',
    running: 'Scoring is running.',
    retrying: 'Scoring hit a temporary problem and will retry.',
    recovering: 'Scoring is recovering from an interruption.',
    failed: 'Scoring stopped after a failure.',
  },
};

const unpublished: Record<ProcessingSubject, string> = {
  scores: 'No scores have been published yet.',
  activity: 'No activity has been published yet.',
};

export const provisionalScores =
  'Showing provisional scores built from the data collected so far. Final scores will replace them.';

interface MessageOptions {
  subject: ProcessingSubject;
  published: boolean;
  // An earlier attempt failed while the current one has not.
  previousFailure?: boolean;
  // The published scores are a partial snapshot that final scores will replace.
  provisional?: boolean;
}

// One sentence group for the single live announcement. Repository counts stay out of it,
// so a checkpoint never re-announces.
export function processingMessage(
  progress: ProcessingProgress,
  { subject, published, previousFailure = false, provisional = false }: MessageOptions
): string {
  const parts = [headline[progress.stage][progress.state]];
  if (previousFailure && !progress.terminal) parts.push('The previous attempt failed.');
  if (progress.retryAt) {
    parts.push(`The next attempt will not start before ${progress.retryAt} (UTC).`);
  }
  if (published && provisional) parts.push(provisionalScores);
  else parts.push(published ? `Showing previously published ${subject}.` : unpublished[subject]);
  return parts.join(' ');
}

export function coverageMessage({ completed, total }: { completed: number; total: number }) {
  return `Repository coverage: ${completed} of ${total} tracked repositories handled, including skipped ones. This is progress so far, not a percentage or time estimate.`;
}
