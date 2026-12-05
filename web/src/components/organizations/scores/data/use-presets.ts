import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import * as z from 'zod';

import { request } from '@/api';
import { apiRoutes } from '@/lib';

import { syncKeys } from '../../sync';
import { parseScoreQuery } from './query-schema';
import { presetSchema, presetsSchema } from './schemas';
import { presetKeys, scoresKeys } from './scores-query';
import type { ScoreQuery } from './types';

export function usePresets(login: string) {
  const base = `${apiRoutes.org(login)}/scores/presets`;
  const client = useQueryClient();
  const presetsKey = presetKeys.detail(login);
  const presets = useQuery({
    queryKey: presetsKey,
    queryFn: async ({ signal }) =>
      (
        await request({
          url: `${apiRoutes.org(login)}/scores/presets`,
          signal,
          schema: presetsSchema,
        })
      ).data,
    retry: false,
  });
  const changed = () => {
    void client.invalidateQueries({ queryKey: presetsKey });
    void client.invalidateQueries({ queryKey: scoresKeys.list({ login }) });
    void client.invalidateQueries({ queryKey: syncKeys.detail(login) });
  };
  const url = (name: string) => `${base}/${encodeURIComponent(name)}`;
  const savePreset = useMutation({
    mutationFn: ({ name, query }: { name: string; query: ScoreQuery }) =>
      request({
        method: 'PUT',
        url: url(name),
        data: parseScoreQuery(JSON.stringify(query)),
        schema: presetSchema,
      }),
    onSuccess: changed,
  });
  const removePreset = useMutation({
    mutationFn: (name: string) =>
      request({ method: 'DELETE', url: url(name), schema: z.literal('') }),
    onSuccess: changed,
  });
  const activatePreset = useMutation({
    mutationFn: (name: string) =>
      request({ method: 'PUT', url: `${url(name)}/active`, schema: presetSchema }),
    onSuccess: changed,
  });
  return { presets, savePreset, removePreset, activatePreset };
}
