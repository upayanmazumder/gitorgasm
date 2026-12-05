import 'server-only';

import { cookies } from 'next/headers';
import type { AxiosInstance } from 'axios';

import { env } from '@/env';

import { createApiClient } from './transport';

const SERVER_TIMEOUT_MS = 5_000;

// Forwards the visitor's session cookie so the API sees the same identity the browser would.
export async function serverClient(): Promise<AxiosInstance> {
  const cookie = (await cookies()).toString();
  const client = createApiClient(env.API_ORIGIN);
  client.defaults.timeout = SERVER_TIMEOUT_MS;
  if (cookie) client.defaults.headers.common.Cookie = cookie;
  return client;
}
