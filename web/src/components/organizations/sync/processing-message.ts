import type { OutstandingState, ProcessingProgress, ProcessingSubject, Stage } from './processing';

const headline: Record<Stage, Record<OutstandingState, string>> = {
  ingestion: {
    queued: 'Collecting activity is queued.',
    running: 'Collecting activity from GitHub.',
    retrying: "Collecting activity hit a problem. We'll try again.",
    recovering: 'Collecting activity is resuming after an interruption.',
    failed: 'Collecting activity stopped after an error.',
  },
  scoring: {
    queued: 'Scoring is queued.',
    running: 'Scoring is running.',
    retrying: "Scoring hit a problem. We'll try again.",
    recovering: 'Scoring is resuming after an interruption.',
    failed: 'Scoring stopped after an error.',
  },
};

const notReady: Record<ProcessingSubject, string> = {
  scores: 'No scores are ready yet.',
  activity: 'No activity is ready yet.',
};

export const provisionalScores =
  'These are early results from the data collected so far. Final scores will replace them.';

interface MessageOptions {
  subject: ProcessingSubject;
  published: boolean;
  // An earlier attempt failed while the current one has not.
  previousFailure?: boolean;
  // The ready scores are a partial snapshot that final scores will replace.
  provisional?: boolean;
}

export interface ProcessingMessage {
  text: string;
  // Not-before instant of the next attempt. It never says when work finishes.
  at?: string;
}

// One sentence group for the single live announcement. Repository counts stay out of it,
// so a checkpoint never re-announces.
export function processingMessage(
  progress: ProcessingProgress,
  { subject, published, previousFailure = false, provisional = false }: MessageOptions
): ProcessingMessage {
  const parts = [headline[progress.stage][progress.state]];
  if (previousFailure && !progress.terminal) parts.push('The last try failed.');
  if (published && provisional) parts.push(provisionalScores);
  else parts.push(published ? `Showing the last ready ${subject}.` : notReady[subject]);
  const text = parts.join(' ');
  return progress.retryAt ? { text, at: progress.retryAt } : { text };
}

export function coverageMessage({ completed, total }: { completed: number; total: number }) {
  return `${completed} of ${total} repositories done.`;
}
