import type * as z from 'zod';

import type { analyticsStateSchema, countsSchema, overviewSchema } from './schemas';

export type Counts = z.infer<typeof countsSchema>;
export type AnalyticsState = z.infer<typeof analyticsStateSchema>;
export type Overview = z.infer<typeof overviewSchema>;
