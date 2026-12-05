import { keepPreviousData, queryOptions } from '@tanstack/react-query';
import type { AxiosInstance } from 'axios';

import { request } from '@/api';
import type { QueryParams } from '@/api/transport';
import { apiRoutes, createQueryKeys } from '@/lib';

import { parseScoreQuery } from './query-schema';
import { scoreResultSchemaFor } from './schemas';
import type { ScoreQuery, ScoreView } from './types';

export const scoresKeys = createQueryKeys('scores');
export const presetKeys = createQueryKeys('score-presets');

const CALCULATE_TIMEOUT_MS = 30_000;

export interface ScoreRequest {
  view: ScoreView;
  page: number;
  per_page: 10 | 25 | 50 | 100;
  q: string;
  sort?: QueryParams<'/v1/organizations/{login}/scores'>['sort'];
  order?: 'asc' | 'desc';
  // A validated custom query; null reads the default board.
  applied?: ScoreQuery | null;
}

// Equal queries must share a cache entry whatever key order the form produced.
export const canonical = (query: ScoreQuery) =>
  JSON.stringify(parseScoreQuery(JSON.stringify(query)));

const scoresPath = (login: string) => `${apiRoutes.org(login)}/scores`;

function fetchScores(
  login: string,
  req: ScoreRequest,
  signal: AbortSignal,
  client?: AxiosInstance
) {
  const { view, page, per_page, q, sort = 'rank', order = 'asc', applied = null } = req;
  // Defaults are left off the wire so the default board keeps one cache and ETag.
  const params = {
    view,
    page,
    per_page,
    q: q || undefined,
    sort: sort === 'rank' && order === 'asc' ? undefined : sort,
    order: sort === 'rank' && order === 'asc' ? undefined : order,
  };
  const schema = scoreResultSchemaFor(view);
  if (!applied) {
    return request({
      url: scoresPath(login),
      params: params satisfies QueryParams<'/v1/organizations/{login}/scores'>,
      signal,
      schema,
      client,
    });
  }
  return request({
    method: 'POST',
    url: `${scoresPath(login)}/query`,
    params: params satisfies QueryParams<'/v1/organizations/{login}/scores/query', 'post'>,
    data: parseScoreQuery(JSON.stringify(applied)),
    timeout: CALCULATE_TIMEOUT_MS,
    signal,
    schema,
    client,
  });
}

export function scoresQueryOptions(login: string, req: ScoreRequest, client?: AxiosInstance) {
  const { view, page, per_page, q, sort = 'rank', order = 'asc', applied = null } = req;
  // eslint-disable-next-line @tanstack/query/exhaustive-deps -- the key holds every request input; client only picks the origin
  return queryOptions({
    queryKey: scoresKeys.list({
      login,
      query: applied ? canonical(applied) : null,
      view,
      page,
      per_page,
      q,
      sort,
      order,
    }),
    queryFn: ({ signal }) => fetchScores(login, req, signal, client),
    placeholderData: keepPreviousData,
    retry: false,
  });
}
