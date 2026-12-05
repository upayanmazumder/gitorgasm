import * as z from 'zod';

import type { components } from '@/api/generated/schema';
import { pageInfoSchema } from '@/components/common';

import { countSchema, countsSchema } from '../../analytics/data/schemas';
import { scoreRowSchemas } from '../../scores/data/schemas';
import type { ContributorScore, RepositoryScore } from '../../scores/data/types';

type Schemas = components['schemas'];

const instant = z.iso.datetime({ offset: true });

export const publicReportStatusSchema = z.object({
  status: z.enum(['queued', 'collecting', 'ready', 'failed']),
  error_code: z.string().nullable(),
  requested_at: instant,
  finished_at: instant.nullable(),
  data_as_of: instant.nullable(),
}) satisfies z.ZodType<Schemas['PublicReportStatus']>;

export const publicOrganizationSchema = z.object({
  login: z.string(),
  source: z.enum(['installation', 'report', 'none']),
  reports_enabled: z.boolean(),
  data_as_of: instant.nullable(),
  report: publicReportStatusSchema.nullable(),
}) satisfies z.ZodType<Schemas['PublicOrganization']>;

export const publicOverviewSchema = z.object({
  login: z.string(),
  source: z.enum(['installation', 'report']),
  data_as_of: instant.nullable(),
  from: instant.nullable(),
  to: instant.nullable(),
  repository_count: countSchema,
  repositories_scanned: countSchema.nullable(),
  member_count: countSchema.nullable(),
  member_count_capped: z.boolean(),
  active_contributors: countSchema,
  counts: countsSchema,
  top_contributors: z.array(
    z.object({
      user_id: z.int().positive(),
      user_login: z.string(),
      event_count: countSchema,
    })
  ),
}) satisfies z.ZodType<Schemas['PublicOverview']>;

export const publicRepositoriesSchema = z.object({
  data: z.array(
    z.object({
      github_id: z.number().int().positive(),
      name: z.string(),
      full_name: z.string(),
      description: z.string().nullable(),
      fork: z.boolean(),
      archived: z.boolean(),
      language: z.string().nullable(),
      stargazers: z.number().int(),
      pushed_at: instant.nullable(),
    })
  ),
  page: pageInfoSchema,
}) satisfies z.ZodType<{ data: Schemas['PublicRepository'][]; page: Schemas['PageInfo'] }>;

const publicScoresEnvelope = z.object({
  login: z.string(),
  source: z.enum(['installation', 'report']),
  page: pageInfoSchema,
  totals: z.object({ contributors: countSchema, repositories: countSchema }),
  period: z.object({ start: instant.nullable(), end: instant.nullable() }),
  data_as_of: instant.nullable(),
}) satisfies z.ZodType<Omit<Schemas['PublicScores'], 'data'>>;

// The rows array is validated against the requested board only.
export const publicScoresSchemaFor = (view: 'contributors' | 'repositories') =>
  publicScoresEnvelope.extend({ data: z.array(scoreRowSchemas[view]) });

export type PublicReportStatus = z.infer<typeof publicReportStatusSchema>;
export type PublicOrganization = z.infer<typeof publicOrganizationSchema>;
export type PublicOverview = z.infer<typeof publicOverviewSchema>;
export type PublicScores = z.infer<typeof publicScoresEnvelope> & {
  data: (ContributorScore | RepositoryScore)[];
};
