// Single source of truth for the illustrative landing score example, matching Gitorgasm's real balanced defaults (1 commit / 4 merged PR / 3 review).
export const DEFAULT_WEIGHTS = {
  commit: 1,
  mergedPr: 4,
  review: 3,
} as const;

export interface SampleContributor {
  handle: string;
  name: string;
  commits: number;
  mergedPrs: number;
  reviews: number;
  lead?: boolean;
}

const RAW_CONTRIBUTORS: readonly SampleContributor[] = [
  { handle: 'maya-chen', name: 'Maya Chen', commits: 24, mergedPrs: 6, reviews: 12, lead: true },
  { handle: 'dev-kapoor', name: 'Dev Kapoor', commits: 21, mergedPrs: 6, reviews: 5 },
  { handle: 'liam-ng', name: 'Liam Ng', commits: 13, mergedPrs: 4, reviews: 9 },
  { handle: 'sara-k', name: 'Sara K.', commits: 10, mergedPrs: 4, reviews: 7 },
];

export function calculateScore(
  row: Pick<SampleContributor, 'commits' | 'mergedPrs' | 'reviews'>,
  reviewWeight: number = DEFAULT_WEIGHTS.review
): number {
  return (
    row.commits * DEFAULT_WEIGHTS.commit +
    row.mergedPrs * DEFAULT_WEIGHTS.mergedPr +
    row.reviews * reviewWeight
  );
}

const scored = RAW_CONTRIBUTORS.map(row => ({
  ...row,
  score: calculateScore(row),
}));

const topScore = scored[0]?.score ?? 1;

export const SAMPLE_CONTRIBUTORS = scored.map(row => ({
  ...row,
  pct: Math.round((row.score / topScore) * 100),
}));

export const MAYA_SAMPLE = SAMPLE_CONTRIBUTORS[0]!;
