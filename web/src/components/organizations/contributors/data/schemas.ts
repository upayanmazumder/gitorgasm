import * as z from 'zod';

import type { components } from '@/api/generated/schema';
import { pageInfoSchema } from '@/components/common';

import {
  analyticsStateSchema,
  countSchema,
  lastActivityShape,
  periodShape,
  totalsShape,
} from '../../analytics/data';

export const contributorIDSchema = z
  .string()
  .regex(/^[1-9]\d*$/)
  .refine(
    value => value.length < 19 || (value.length === 19 && value <= '9223372036854775807'),
    'Contributor ID is outside the supported range.'
  );

export const repositorySchema = z.object({
  repository_id: z.int().positive(),
  name: z.string(),
  full_name: z.string(),
  ...totalsShape,
});
export const contributorSchema = z.object({
  user_id: z.int().positive(),
  user_login: z.string(),
  ...periodShape,
  ...totalsShape,
  state: analyticsStateSchema,
  repositories: z.object({
    data: z.array(repositorySchema),
    page: pageInfoSchema,
  }),
  ...lastActivityShape,
}) satisfies z.ZodType<components['schemas']['ContributorAnalytics']>;

export const heatmapSchema = z
  .object({
    ...periodShape,
    state: analyticsStateSchema,
    days: z.array(z.object({ date: z.iso.date(), count: countSchema })),
  })
  .refine(value => {
    if (!value.from || !value.to)
      return value.from === null && value.to === null && !value.days.length;
    const start = Date.parse(value.from);
    const length = value.days.length;
    return (
      length > 0 &&
      length <= 3650 &&
      Date.parse(value.to) - start === length * 86_400_000 &&
      value.days.every(
        (day, index) => day.date === new Date(start + index * 86_400_000).toISOString().slice(0, 10)
      )
    );
  }, 'Expected consecutive server-provided UTC days.') satisfies z.ZodType<
  components['schemas']['ContributorHeatmap']
>;

export type Contributor = z.infer<typeof contributorSchema>;
export type Repository = z.infer<typeof repositorySchema>;
export type Heatmap = z.infer<typeof heatmapSchema>;
