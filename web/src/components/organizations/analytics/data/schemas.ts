import * as z from 'zod';

import type { components } from '@/api/generated/schema';

export const countSchema = z.int().nonnegative();
export const countsSchema = z.object({
  commit: countSchema,
  pr_open: countSchema,
  pr_merge: countSchema,
  pr_close_no_merge: countSchema,
  review: countSchema,
  review_comment: countSchema,
  comment: countSchema,
  issue_open: countSchema,
  issue_close: countSchema,
});

const timestampSchema = z.iso.datetime({ offset: true }).nullable();
export const analyticsStateSchema = z.object({
  generation: countSchema,
  scored_generation: countSchema,
  last_ingested_at: timestampSchema,
  last_scored_at: timestampSchema,
  ingestion_failed: z.boolean(),
  input_version: countSchema,
  data_as_of: timestampSchema,
  pending_work: z.boolean(),
  fresh: z.boolean(),
  pending: z.boolean(),
});

// Activity outside the selected period still tells the UI where to look.
export const lastActivityShape = { last_activity_at: timestampSchema };
export const periodShape = { from: timestampSchema, to: timestampSchema };
export const totalsShape = {
  counts: countsSchema,
  additions: countSchema,
  deletions: countSchema,
};
export const overviewSchema = z.object({
  ...periodShape,
  state: analyticsStateSchema,
  repository_count: countSchema,
  member_count: countSchema,
  team_count: countSchema,
  active_contributors: countSchema,
  counts: countsSchema,
  top_contributors: z.array(
    z.object({
      user_id: z.int().positive(),
      user_login: z.string(),
      event_count: countSchema,
    })
  ),
  ...lastActivityShape,
}) satisfies z.ZodType<components['schemas']['AnalyticsOverview']>;

export type Counts = z.infer<typeof countsSchema>;
export type AnalyticsState = z.infer<typeof analyticsStateSchema>;
export type Overview = z.infer<typeof overviewSchema>;
