'use client';

import { useEffect, useState } from 'react';
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import * as z from 'zod';

import { request } from '@/api';
import type { QueryParams } from '@/api/transport';
import { repositoriesSchema } from '@/components/organizations/repositories';
import { apiRoutes } from '@/lib';

const DEBOUNCE_MS = 250;
const contributorsSchema = z.object({
  data: z.array(
    z.object({
      user_id: z.number().int().positive(),
      user_login: z.string(),
      event_count: z.number(),
    })
  ),
});

export interface PickerOption {
  value: string;
  label: string;
}

// Typing updates the box at once; the search waits until typing pauses. Nothing loads until the
// list is first opened.
export function usePickerSearch() {
  const [text, setText] = useState('');
  const [opened, setOpened] = useState(false);
  const [q, setQ] = useState('');
  useEffect(() => {
    const timer = window.setTimeout(() => setQ(text.trim()), DEBOUNCE_MS);
    return () => window.clearTimeout(timer);
  }, [text]);
  return { text, setText, q, opened, onOpen: () => setOpened(true) };
}

export function useRepositoryOptions(login: string, q: string, enabled: boolean) {
  return useQuery({
    enabled,
    queryKey: ['score-repository-options', login, q],
    queryFn: ({ signal }) =>
      request({
        url: `${apiRoutes.org(login)}/repositories`,
        params: {
          per_page: 25,
          ...(q ? { q } : {}),
        } satisfies QueryParams<'/v1/organizations/{login}/repositories'>,
        signal,
        schema: repositoriesSchema,
      }),
    select: page => page.data.map(r => ({ value: r.full_name, label: r.full_name })),
    placeholderData: keepPreviousData,
    staleTime: 60_000,
    retry: false,
  });
}

export function useContributorOptions(login: string, q: string, enabled: boolean) {
  return useQuery({
    enabled,
    queryKey: ['score-contributor-options', login, q],
    queryFn: ({ signal }) =>
      request({
        url: `${apiRoutes.org(login)}/contributors`,
        params: (q ? { q } : {}) satisfies QueryParams<'/v1/organizations/{login}/contributors'>,
        signal,
        schema: contributorsSchema,
      }),
    select: page => page.data.map(c => ({ value: String(c.user_id), label: c.user_login })),
    placeholderData: keepPreviousData,
    staleTime: 60_000,
    retry: false,
  });
}
