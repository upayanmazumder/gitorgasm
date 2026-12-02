import type { ScoreResult } from '../data';

export const counts = {
  commits: 1,
  pullRequests: 2,
  reviews: 3,
  reviewComments: 4,
  issues: 5,
  comments: 6,
};
export const totals = {
  score: 9,
  rank: 1,
  additions: 12,
  deletions: 4,
  counts,
  breakdown: {
    commits: 1,
    pullRequests: 2,
    reviews: 3,
    reviewComments: 4,
    issues: 5,
    comments: 6,
    penalties: -12,
  },
};
export const daily: ScoreResult = {
  data: {
    contributors: [{ ...totals, userId: 9, userLogin: 'alice' }],
    repositories: [{ ...totals, repoName: 'acme/api' }],
    teams: [{ ...totals, teamSlug: 'empty', teamName: 'Empty team', memberCount: 0 }],
  },
  state: {
    generation: 1,
    scored_generation: 1,
    last_ingested_at: null,
    last_scored_at: null,
    ingestion_failed: false,
    input_version: 1,
    data_as_of: null,
    pending_work: false,
  },
  fresh: true,
};
export const rules = {
  basePoints: [{ type: 'commit' as const, points: 1 }],
  multipliers: [],
  reviewStateWeights: [],
  dailyQuotas: [],
  diminishingReturns: { weeklyThreshold: 10, decayFactor: 0.1, floorFraction: 0.2 },
  zeroPointConditions: [],
  spamPenalty: -1,
  prClosedNoMergePenalty: -1,
};
