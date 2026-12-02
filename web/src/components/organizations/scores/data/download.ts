import * as z from 'zod';

import { request } from '@/api';

import { parseScoreQuery } from './query-schema';
import type { ScoreQuery, ScoreView } from './types';
import { scoresPath } from './use-scores';

export function downloadBlob(blob: Blob, name: string): void {
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement('a');
  anchor.href = url;
  anchor.download = name;
  document.body.append(anchor);
  anchor.click();
  anchor.remove();
  setTimeout(() => URL.revokeObjectURL(url), 0);
}

export async function exportScores(
  login: string,
  view: ScoreView,
  query: ScoreQuery
): Promise<void> {
  const blob = await request({
    method: 'POST',
    url: `${scoresPath(login)}/export`,
    params: { view },
    data: parseScoreQuery(JSON.stringify(query)),
    responseType: 'blob',
    schema: z.instanceof(Blob),
    timeout: 30_000,
  });
  downloadBlob(blob, `gitorgasm-${view}.csv`);
}

export function exportScoreQuery(query: ScoreQuery): void {
  const validated = parseScoreQuery(JSON.stringify(query));
  downloadBlob(
    new Blob([JSON.stringify(validated)], { type: 'application/json' }),
    'gitorgasm-scoring-options.json'
  );
}
