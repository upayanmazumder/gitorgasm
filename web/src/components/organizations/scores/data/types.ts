import type * as z from 'zod';

import type { QueryParams } from '@/api/transport';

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

export interface ScoreRequest {
  view: ScoreView;
  page: number;
  per_page: 10 | 25 | 50 | 100;
  q: string;
  sort?: QueryParams<'/v1/organizations/{login}/scores'>['sort'];
  order?: 'asc' | 'desc';
  // A validated custom query; null reads the default board.
  applied?: ScoreQuery | null;
}
