import { describe, expect, it } from 'vitest';

import { ApiError, isOrganizationMissing, readFailure, REAUTHENTICATION_CODE } from '..';

const failure = (init: ConstructorParameters<typeof ApiError>[0]) =>
  readFailure(new ApiError(init), 'things', 'acme');

describe('readFailure', () => {
  it('prefers reauthentication over every status', () => {
    const result = failure({ message: 'raw', code: REAUTHENTICATION_CODE, status: 403 });
    expect(result).toMatchObject({ signIn: true });
    expect(result.denied).toBeUndefined();
    expect(result.message).toBe('Your GitHub authorization expired. Sign in with GitHub again.');
  });

  it('asks an unauthenticated user to sign in', () => {
    expect(failure({ message: 'raw', status: 401 })).toEqual({
      message: 'Your session ended. Sign in again.',
      signIn: true,
    });
  });

  it('keeps rate limits ahead of denied access and uses the supplied copy', () => {
    expect(failure({ message: 'raw', code: 'github_rate_limited', status: 403 })).toEqual({
      message: 'GitHub limited requests. Wait a minute, then try again.',
      signIn: false,
    });
    expect(
      readFailure(new ApiError({ message: 'raw', status: 429 }), 'x', 'acme', 'Slow down')
    ).toEqual({
      message: 'Slow down',
      signIn: false,
    });
  });

  it('reports an unknown organization before the generic 404 branch', () => {
    const error = new ApiError({ message: 'raw', code: 'organization_not_found', status: 404 });
    expect(isOrganizationMissing(error)).toBe(true);
    expect(readFailure(error, 'things', 'acme')).toEqual({
      message: "We couldn't find acme, or you don't have access to it.",
      signIn: false,
      denied: true,
      notFound: true,
    });
  });

  it('marks 403 and 404 as denied', () => {
    for (const status of [403, 404]) {
      expect(failure({ message: 'raw', status })).toEqual({
        message: 'Your access to acme changed.',
        signIn: false,
        denied: true,
      });
    }
  });

  it('describes outages, GitHub failures, and unknown errors without upstream text', () => {
    const outage = failure({ message: 'secret', code: 'ERR_NETWORK' });
    expect(outage.message).toBe(
      'Could not load things. The service may be temporarily unavailable. Try again in a moment.'
    );
    expect(failure({ message: 'secret', code: 'github_unavailable', status: 502 }).message).toBe(
      'Could not load things. GitHub did not answer. Try again in a moment.'
    );
    for (const error of [
      new Error('secret'),
      'secret',
      new ApiError({ message: 'secret', status: 400 }),
    ]) {
      const result = readFailure(error, 'things', 'acme');
      expect(result).toEqual({
        message: 'Could not load things. Try again.',
        signIn: false,
        generic: true,
      });
    }
  });
});
