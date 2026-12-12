import type { UseQueryResult } from '@tanstack/react-query';
import type * as z from 'zod';

import type { activeRepositorySchema, processingSchema, syncStatusSchema } from './schemas';

export type SyncStatus = z.infer<typeof syncStatusSchema>;
export type Processing = z.infer<typeof processingSchema>;
export type ActiveRepository = z.infer<typeof activeRepositorySchema>;

export interface ProcessingMessage {
  text: string;
  // Not-before instant of the next attempt. It never says when work finishes.
  at?: string;
}

export type Stage = 'ingestion' | 'scoring';
export type StageState = Processing['ingestion']['state'];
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

export type SyncStatusQuery = UseQueryResult<SyncStatus, Error>;
