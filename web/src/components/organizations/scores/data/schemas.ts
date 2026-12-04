import * as z from 'zod';

import { scoringStateSchema } from '../../sync';
import { scoreQuerySchema } from './query-schema';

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
export const scoreResultSchema = z.object({
  data: z.object({
    contributors: z.array(contributorScoreSchema),
    repositories: z.array(repositoryScoreSchema),
    teams: z.array(teamScoreSchema),
  }),
  state: scoringStateSchema,
  fresh: z.boolean(),
  // Optional: only default reads from newer servers say whether the snapshot is partial.
  provisional: z.boolean().optional(),
});
export const presetSchema = z.object({
  name: z.string(),
  query: scoreQuerySchema,
  is_active: z.boolean(),
});
export const presetsSchema = z.object({ data: z.array(presetSchema) });
