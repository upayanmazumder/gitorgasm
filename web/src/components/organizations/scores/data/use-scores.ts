import { useEffect, useRef } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import * as z from 'zod';

import { request } from '@/api';
import { createQueryKeys } from '@/lib';

import { syncKeys, useSyncStatus } from '../../sync';
import { parseScoreQuery } from './query-schema';
import { presetSchema, presetsSchema, scoreResultSchema } from './schemas';
import type { ScoreQuery } from './types';

const scoresKeys = createQueryKeys('scores');
const presetKeys = createQueryKeys('score-presets');

export const scoresPath = (login: string) =>
  `/v1/organizations/${encodeURIComponent(login)}/scores`;
export const scoreKey = (login: string) => scoresKeys.detail(scoresPath(login));
const CALCULATE_TIMEOUT_MS = 30_000;

export function useScores(login: string) {
  const base = scoresPath(login);
  const client = useQueryClient();
  const sync = useSyncStatus(login);
  const presetsKey = presetKeys.detail(base);
  const daily = useQuery({
    queryKey: scoreKey(login),
    queryFn: ({ signal }) => request({ url: scoresPath(login), signal, schema: scoreResultSchema }),
    retry: false,
  });
  const refetch = daily.refetch;
  const revision = sync.data ? JSON.stringify(sync.data.scoring) : undefined;
  const previous = useRef(revision);
  useEffect(() => {
    if (revision && revision !== previous.current) {
      previous.current = revision;
      void refetch();
    }
  }, [revision, refetch]);
  const presets = useQuery({
    queryKey: presetsKey,
    queryFn: async ({ signal }) =>
      (await request({ url: `${base}/presets`, signal, schema: presetsSchema })).data,
    retry: false,
  });
  const calculate = useMutation({
    mutationFn: (query: ScoreQuery) =>
      request({
        method: 'POST',
        url: `${base}/query`,
        data: parseScoreQuery(JSON.stringify(query)),
        schema: scoreResultSchema,
        timeout: CALCULATE_TIMEOUT_MS,
      }),
  });
  const changed = () => {
    void client.invalidateQueries({ queryKey: presetsKey });
    void client.invalidateQueries({ queryKey: scoreKey(login) });
    void client.invalidateQueries({ queryKey: syncKeys.detail(login) });
  };
  const savePreset = useMutation({
    mutationFn: ({ name, query }: { name: string; query: ScoreQuery }) =>
      request({
        method: 'PUT',
        url: `${base}/presets/${encodeURIComponent(name)}`,
        data: parseScoreQuery(JSON.stringify(query)),
        schema: presetSchema,
      }),
    onSuccess: changed,
  });
  const removePreset = useMutation({
    mutationFn: (name: string) =>
      request({
        method: 'DELETE',
        url: `${base}/presets/${encodeURIComponent(name)}`,
        schema: z.literal(''),
      }),
    onSuccess: changed,
  });
  const activatePreset = useMutation({
    mutationFn: (name: string) =>
      request({
        method: 'PUT',
        url: `${base}/presets/${encodeURIComponent(name)}/active`,
        schema: presetSchema,
      }),
    onSuccess: changed,
  });
  return { daily, presets, calculate, savePreset, removePreset, activatePreset, sync };
}
