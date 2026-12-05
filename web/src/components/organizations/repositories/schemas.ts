import * as z from 'zod';

import type { components } from '@/api/generated/schema';
import { pageInfoSchema } from '@/components/common';

export const repositoriesSchema = z.object({
  data: z.array(
    z.object({
      github_id: z.number().int().positive(),
      name: z.string(),
      full_name: z.string(),
      description: z.string().nullable(),
      private: z.boolean(),
      fork: z.boolean(),
      archived: z.boolean(),
      visibility: z.string().nullable(),
      default_branch: z.string().nullable(),
      language: z.string().nullable(),
      stargazers: z.number().int(),
      pushed_at: z.iso.datetime({ offset: true }).nullable(),
      synced_at: z.iso.datetime({ offset: true }),
    })
  ),
  page: pageInfoSchema,
}) satisfies z.ZodType<{
  data: components['schemas']['Repository'][];
  page: components['schemas']['PageInfo'];
}>;

export type Repository = z.infer<typeof repositoriesSchema>['data'][number];
