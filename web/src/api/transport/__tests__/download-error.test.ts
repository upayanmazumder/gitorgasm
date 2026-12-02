// @vitest-environment node
import { AxiosError, type AxiosAdapter } from 'axios';
import { describe, expect, it } from 'vitest';
import * as z from 'zod';

import { createApiClient, request } from '..';
import { isApiError } from '../../errors';

function downloadFailure(status: number, body: string) {
  const client = createApiClient('/api');
  const adapter: AxiosAdapter = async config => {
    const response = {
      status,
      statusText: '',
      data: new Blob([body]),
      headers: {},
      config,
    };
    throw new AxiosError('Request failed', 'ERR_BAD_RESPONSE', config, undefined, response);
  };
  client.defaults.adapter = adapter;
  return request({
    method: 'POST',
    url: '/v1/organizations/acme/scores/export',
    responseType: 'blob',
    schema: z.instanceof(Blob),
    client,
  });
}

describe('download errors', () => {
  it('retains the server scoring conflict rather than treating its Blob as invalid CSV', async () => {
    const error: unknown = await downloadFailure(
      409,
      JSON.stringify({
        error: { code: 'scores_changed', message: 'Scoring inputs changed.', request_id: 'r1' },
      })
    ).catch((failure: unknown) => failure);
    if (!isApiError(error)) throw new Error('Expected ApiError');
    expect(error.status).toBe(409);
    expect(error.code).toBe('scores_changed');
  });

  it('preserves a non-JSON proxy failure without reflecting its body', async () => {
    const error: unknown = await downloadFailure(502, '<html>private-proxy-body</html>').catch(
      (failure: unknown) => failure
    );
    if (!isApiError(error)) throw new Error('Expected ApiError');
    expect(error.status).toBe(502);
    expect(error.message).not.toContain('private-proxy-body');
  });
});
