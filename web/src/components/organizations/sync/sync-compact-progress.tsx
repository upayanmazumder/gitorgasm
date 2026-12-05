import { StatusLabel } from '@/components/common';

import { processingProgress, type Stage } from './processing';
import { coverageMessage } from './processing-message';
import type { SyncStatus } from './schemas';

const stageLabel: Record<Stage, { working: string; stopped: string }> = {
  ingestion: { working: 'Collecting activity', stopped: 'Collecting activity stopped' },
  scoring: { working: 'Scoring', stopped: 'Scoring stopped' },
};

// The top bar badge already announces sync state, so this line stays out of live regions.
export function SyncCompactProgress({ status }: { status: SyncStatus }) {
  const progress = processingProgress(status);
  if (!progress) return null;
  const label = stageLabel[progress.stage];
  return (
    <div className="flex flex-wrap items-center gap-2 text-sm">
      <StatusLabel tone={progress.terminal ? 'error' : 'working'}>
        {progress.terminal ? label.stopped : label.working}
      </StatusLabel>
      {progress.coverage && (
        <span className="text-muted-foreground tabular">{coverageMessage(progress.coverage)}</span>
      )}
    </div>
  );
}
