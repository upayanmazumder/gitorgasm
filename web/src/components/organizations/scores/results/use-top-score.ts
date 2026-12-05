import { useState } from 'react';

import type { ScoreRow } from '../data';

// Bars scale to page 1's leader so they stay comparable across pages of one query.
export function useTopScore(scope: string, page: number, rows: ScoreRow[]): number {
  const [cached, setCached] = useState<{ scope: string; score: number } | null>(null);
  const first = page === 1 ? rows[0]?.score : undefined;
  if (first !== undefined && (cached?.scope !== scope || cached.score !== first)) {
    setCached({ scope, score: first });
  }
  if (first !== undefined) return first;
  if (cached?.scope === scope) return cached.score;
  return Math.max(0, ...rows.map(row => row.score));
}
