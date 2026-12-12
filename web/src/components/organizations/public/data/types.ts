import type * as z from 'zod';

import type { QueryParams } from '@/api/transport';

import type { ContributorScore, RepositoryScore } from '../../scores/data/types';
import type {
  publicOrganizationSchema,
  publicOverviewSchema,
  publicReportStatusSchema,
  publicScoresEnvelope,
} from './schemas';

export type PublicRepositoryParams = QueryParams<'/v1/public/organizations/{login}/repositories'>;
export type PublicScoreParams = QueryParams<'/v1/public/organizations/{login}/scores'> & {
  view: 'contributors' | 'repositories';
};
export type PublicReportStatus = z.infer<typeof publicReportStatusSchema>;
export type PublicOrganization = z.infer<typeof publicOrganizationSchema>;
export type PublicOverview = z.infer<typeof publicOverviewSchema>;
export type PublicScores = z.infer<typeof publicScoresEnvelope> & {
  data: (ContributorScore | RepositoryScore)[];
};
