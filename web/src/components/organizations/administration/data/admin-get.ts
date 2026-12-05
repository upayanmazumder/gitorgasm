import type { QueryClient } from '@tanstack/react-query';
import type { AxiosInstance } from 'axios';
import type { output as ZodOutput, ZodType } from 'zod';

import { isApiError, request } from '@/api';
import { apiRoutes } from '@/lib';

import { accessKeys } from './keys';

interface Context {
  client: QueryClient;
  signal: AbortSignal;
  // The server prefetch passes its own transport.
  axios?: AxiosInstance;
}

export function administrationPath(login: string, suffix = '', version: 'v1' | 'v2' = 'v1') {
  const base =
    version === 'v1' ? apiRoutes.org(login) : `/v2/organizations/${encodeURIComponent(login)}`;
  return `${base}/administration${suffix}`;
}

export async function adminGet<S extends ZodType>(
  { client, signal, axios }: Context,
  login: string,
  suffix: string,
  schema: S,
  params?: Record<string, string | number | null | undefined>,
  version: 'v1' | 'v2' = 'v1'
): Promise<ZodOutput<S>> {
  try {
    return await request({
      url: administrationPath(login, suffix, version),
      params,
      signal,
      schema,
      client: axios,
    });
  } catch (error) {
    // A denied read means the capability changed, so the gate must check it again.
    if (isApiError(error) && (error.status === 403 || error.status === 404)) {
      void client.invalidateQueries({ queryKey: accessKeys.detail(login) });
    }
    throw error;
  }
}
