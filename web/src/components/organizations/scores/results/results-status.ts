import type { StatusTone } from '@/components/common';

import { provisionalScores } from '../../sync';
import type { ScoreResult } from '../data';

interface Flags {
  result: ScoreResult;
  stale: boolean;
  pending: boolean;
}

export function resultsBadge({ result, stale, pending }: Flags): {
  tone: StatusTone;
  label: string;
} {
  if (pending || result.stale === true) return { tone: 'working', label: 'Updating…' };
  if (result.provisional === true) return { tone: 'warning', label: 'Early results' };
  if (result.fresh && !stale) return { tone: 'success', label: 'Up to date' };
  if (result.state.ingestion_failed) return { tone: 'error', label: 'Update failed' };
  return { tone: 'warning', label: 'Out of date' };
}

// Explains anything short of current, final scores; null when the badge says it all.
export function resultsMessage({ result, stale, pending }: Flags): string | null {
  const provisional = result.provisional === true;
  const main = pending
    ? 'Calculating new scores. Previous results stay visible.'
    : result.stale === true
      ? 'Showing the last results for these filters while new scores are prepared.'
      : stale
        ? 'These results use older data. New scores load when they are ready.'
        : provisional
          ? provisionalScores
          : result.fresh
            ? null
            : result.state.ingestion_failed
              ? 'The last update failed. These scores may be out of date.'
              : "Scores may be out of date. The latest update isn't done yet.";
  const extra = (pending || stale) && provisional ? provisionalScores : null;
  return [main, extra].filter(Boolean).join(' ') || null;
}
