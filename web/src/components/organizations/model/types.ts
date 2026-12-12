import type * as z from 'zod';

import type { organizationsSchema } from './schemas';

export type Organization = z.infer<typeof organizationsSchema>['data'][number];
