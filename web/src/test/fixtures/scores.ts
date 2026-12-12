import type { ScoreResult } from '@/components/organizations/scores/data';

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
const state = {
  generation: 1,
  scored_generation: 1,
  last_ingested_at: null,
  last_scored_at: null,
  ingestion_failed: false,
  input_version: 1,
  data_as_of: null,
  pending_work: false,
};
export const daily: ScoreResult = {
  data: [{ ...totals, userId: 9, userLogin: 'alice' }],
  page: { page: 1, per_page: 25, total_items: 1, total_pages: 1 },
  totals: { contributors: 1, repositories: 1, teams: 1 },
  period: { start: '2026-01-01T00:00:00Z', end: '2026-01-31T00:00:00Z' },
  state,
  fresh: true,
};
export const repositoryBoard: ScoreResult = {
  ...daily,
  data: [{ ...totals, repoName: 'acme/api' }],
};
export const teamBoard: ScoreResult = {
  ...daily,
  data: [{ ...totals, teamSlug: 'empty', teamName: 'Empty team', memberCount: 0 }],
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

export const boardFor = (view?: unknown): ScoreResult =>
  view === 'teams' ? teamBoard : view === 'repositories' ? repositoryBoard : daily;
