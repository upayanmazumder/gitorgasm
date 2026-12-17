import * as z from 'zod';

import type { components } from '@/api/generated/schema';

import { scoringStateSchema } from '../../sync';
import { scoreQuerySchema } from './query-schema';
import type { ScoreResult, ScoreView } from './types';

const count = z.number().int().nonnegative();
const categories = {
  commits: count,
  pullRequests: count,
  reviews: count,
  reviewComments: count,
  issues: count,
  comments: count,
};
const totals = {
  rank: z.number().int().positive(),
  score: z.number(),
  counts: z.object(categories),
  breakdown: z.object({
    commits: z.number(),
    pullRequests: z.number(),
    reviews: z.number(),
    reviewComments: z.number(),
    issues: z.number(),
    comments: z.number(),
    penalties: z.number(),
  }),
  additions: z.number().int(),
  deletions: z.number().int(),
};
export const contributorScoreSchema = z.object({
  ...totals,
  userId: z.number().int().positive().max(Number.MAX_SAFE_INTEGER),
  userLogin: z.string(),
});
export const repositoryScoreSchema = z.object({ ...totals, repoName: z.string() });
export const teamScoreSchema = z.object({
  ...totals,
  teamSlug: z.string(),
  teamName: z.string(),
  memberCount: count,
});
const pageInfoSchema = z.object({
  page: z.number().int().positive(),
  per_page: z.number().int().positive(),
  total_items: count,
  total_pages: count,
});
const envelope = z.object({
  page: pageInfoSchema,
  totals: z.object({ contributors: count, repositories: count, teams: count }),
  period: z.object({
    start: z.iso.datetime({ offset: true }).nullable(),
    end: z.iso.datetime({ offset: true }).nullable(),
  }),
  state: scoringStateSchema,
  fresh: z.boolean(),
  // Optional: only default reads from newer servers say whether the snapshot is partial.
  provisional: z.boolean().optional(),
  // The last final result of these filters, shown while a sync prepares new scores.
  stale: z.boolean().optional(),
}) satisfies z.ZodType<Omit<components['schemas']['Scores'], 'data'>>;
export const scoreRowSchemas = {
  contributors: contributorScoreSchema,
  repositories: repositoryScoreSchema,
  teams: teamScoreSchema,
};
export const scoreResultSchema = envelope.extend({
  data: z.array(z.union([contributorScoreSchema, repositoryScoreSchema, teamScoreSchema])),
});
// The rows array is validated against the requested board only.
export const scoreResultSchemaFor = (view: ScoreView): z.ZodType<ScoreResult> =>
  envelope.extend({ data: z.array(scoreRowSchemas[view]) });
export const presetSchema = z.object({
  name: z.string(),
  query: scoreQuerySchema,
  is_active: z.boolean(),
});
export const presetsSchema = z.object({ data: z.array(presetSchema) });
