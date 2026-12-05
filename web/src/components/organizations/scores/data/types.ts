import type * as z from 'zod';

import type { scoreQuerySchema } from './query-schema';
import type {
  contributorScoreSchema,
  presetSchema,
  repositoryScoreSchema,
  scoreResultSchema,
  teamScoreSchema,
} from './schemas';

export type ContributorScore = z.infer<typeof contributorScoreSchema>;
export type RepositoryScore = z.infer<typeof repositoryScoreSchema>;
export type TeamScore = z.infer<typeof teamScoreSchema>;
export type ScoreResult = z.infer<typeof scoreResultSchema>;
export type ScoreRow = ContributorScore | RepositoryScore | TeamScore;
export type ScoreQuery = z.infer<typeof scoreQuerySchema>;
export type Preset = z.infer<typeof presetSchema>;
export type ScoreView = 'contributors' | 'repositories' | 'teams';
export type ScoreTotals = Pick<
  ContributorScore,
  'score' | 'counts' | 'breakdown' | 'additions' | 'deletions'
>;
