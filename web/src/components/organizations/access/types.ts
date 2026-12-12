import type * as z from 'zod';

import type { installationAccessSchema } from './schemas';

export type InstallationAccess = z.infer<typeof installationAccessSchema>;
export type Requirement = InstallationAccess['requirements'][number];
