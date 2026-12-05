import { SERVICE_UNAVAILABLE, SESSION_ENDED } from '@/components/common/copy';

import { isApiError } from './api-error';
import { REAUTHENTICATION_CODE, scoreStateMessage } from './codes';
import { isServiceUnavailable } from './service-unavailable';

export interface ReadFailure {
  message: string;
  signIn: boolean;
  // True when access to the organization was refused or the organization is not visible.
  denied?: boolean;
  // True when the cause is only a failed or unreachable read, with no specific advice.
  generic?: boolean;
  // True when the organization does not exist for this user, so page copy about it would mislead.
  notFound?: boolean;
}

export const ORGANIZATION_NOT_FOUND_CODE = 'organization_not_found';

export function isOrganizationMissing(error: unknown): boolean {
  return isApiError(error) && error.code === ORGANIZATION_NOT_FOUND_CODE;
}

// Never returns ApiError.message: the text can carry upstream detail.
export function readFailure(
  error: unknown,
  subject: string,
  org: string,
  rateLimited = 'GitHub limited requests. Wait a minute, then try again.'
): ReadFailure {
  const status = isApiError(error) ? error.status : undefined;
  const code = isApiError(error) ? error.code : undefined;
  if (code === REAUTHENTICATION_CODE) {
    return {
      message: 'Your GitHub authorization expired. Sign in with GitHub again.',
      signIn: true,
    };
  }
  if (status === 401) return { message: SESSION_ENDED, signIn: true };
  if (code === 'github_rate_limited' || status === 429) {
    return { message: rateLimited, signIn: false };
  }
  if (isOrganizationMissing(error)) {
    return {
      message: `We couldn't find ${org}, or you don't have access to it.`,
      signIn: false,
      denied: true,
      notFound: true,
    };
  }
  if (status === 404 || status === 403) {
    return { message: `Your access to ${org} changed.`, signIn: false, denied: true };
  }
  const scoreMessage = scoreStateMessage(code);
  if (scoreMessage) return { message: scoreMessage, signIn: false };
  if (isServiceUnavailable(error)) {
    return {
      message: `Could not load ${subject}. ${SERVICE_UNAVAILABLE}`,
      signIn: false,
      generic: true,
    };
  }
  if (code === 'github_unavailable') {
    return {
      message: `Could not load ${subject}. GitHub did not answer. Try again in a moment.`,
      signIn: false,
      generic: true,
    };
  }
  return { message: `Could not load ${subject}. Try again.`, signIn: false, generic: true };
}
