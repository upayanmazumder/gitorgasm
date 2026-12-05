import type { StatusTone } from '@/components/common';

import type { SyncStatus } from './schemas';

type SyncError = NonNullable<SyncStatus['error']>;

export const syncErrorReason: Record<SyncError, string> = {
  github_rate_limited: 'GitHub rate limit reached.',
  github_unavailable: 'GitHub is unavailable.',
  github_forbidden: 'GitHub denied access.',
  installation_not_found: 'The GitHub App is no longer installed.',
  installation_suspended: 'The GitHub App is suspended.',
  github_invalid: "GitHub sent a response we couldn't read.",
  interrupted: 'The sync was interrupted.',
  internal_error: 'Something went wrong on our side.',
};

// People sync stores the same codes; legacy codes from older workers still read sensibly.
export function peopleErrorReason(code: string): string {
  const known: Partial<Record<string, string>> = syncErrorReason;
  return known[code] ?? `GitHub reported: ${code.replaceAll('_', ' ')}.`;
}

export function repositoryBadge(state: SyncStatus['state']): { tone: StatusTone; label: string } {
  if (state === 'queued' || state === 'running') return { tone: 'working', label: 'Syncing' };
  if (state === 'failed') return { tone: 'error', label: 'Failed' };
  if (state === 'succeeded') return { tone: 'success', label: 'Synced' };
  return { tone: 'neutral', label: 'Not synced yet' };
}

// Older servers report no processing, so this only says that work remains.
export function scoringNote(status: SyncStatus, pending: boolean): string | null {
  if (pending) return 'Collecting activity or scoring is in progress.';
  if (status.scoring.input_version < 3) {
    return "Activity is still being collected. Scores appear once it's done.";
  }
  return status.scoring.last_scored_at ? null : 'No scores are ready yet.';
}
