import type { UseQueryResult } from '@tanstack/react-query';
import type * as z from 'zod';

import type { contributorSchema, heatmapSchema, repositorySchema } from './schemas';

export type Contributor = z.infer<typeof contributorSchema>;
export type Repository = z.infer<typeof repositorySchema>;
export type Heatmap = z.infer<typeof heatmapSchema>;

export type ProfileQuery = UseQueryResult<Contributor>;
export type HeatmapQuery = UseQueryResult<Heatmap>;
