import { isApiError, isServiceUnavailable, REAUTHENTICATION_CODE } from '@/api';

import { type Capability } from '../data';

export type BlockedKind =
  'signed_out' | 'reauthorize' | 'no_access' | NonNullable<Capability['reason']>;

export interface NoticeCopy {
  heading: string;
  body: string[];
}

// Only these three failures prove that what you can do is unavailable. Anything else may be transient.
export function definitiveBlock(error: unknown): BlockedKind | null {
  if (!isApiError(error)) return null;
  if (error.code === REAUTHENTICATION_CODE) return 'reauthorize';
  if (error.status === 401) return 'signed_out';
  if (error.status === 404) return 'no_access';
  return null;
}

export function blockedKind(error: unknown, data: Capability | undefined): BlockedKind | null {
  return definitiveBlock(error) ?? (data && !data.can_manage ? (data.reason ?? 'not_owner') : null);
}

export function noticeCopy(kind: BlockedKind, org: string, actorLogin: string): NoticeCopy {
  switch (kind) {
    case 'signed_out':
      return {
        heading: 'Sign in to manage people',
        body: [`Sign in with GitHub to manage people in ${org}.`],
      };
    case 'reauthorize':
      return {
        heading: 'Sign in with GitHub again',
        body: [`Your GitHub sign-in expired or was revoked. Sign in again to manage ${org}.`],
      };
    case 'no_access':
      return {
        heading: 'Organization not available',
        body: [`You can't open ${org}, or the GitHub App isn't installed there.`],
      };
    case 'not_owner':
      return {
        heading: 'Only owners can manage people',
        body: [
          `You're signed in as ${actorLogin}. Only owners of ${org} can invite people or change roles.`,
        ],
      };
    case 'members_permission_required':
      return {
        heading: 'The GitHub App needs member access',
        body: [
          `Gitorgasm needs the Members read and write permission in ${org}.`,
          'An owner must approve it for the Gitorgasm app on GitHub. Then check again.',
        ],
      };
    case 'installation_suspended':
      return {
        heading: 'The GitHub App is suspended',
        body: [`The Gitorgasm app is suspended in ${org}. An owner must unsuspend it on GitHub.`],
      };
    case 'unsupported_account':
      return {
        heading: 'People management is not available',
        body: [
          `${org} isn't a GitHub organization. Gitorgasm manages people only in organizations.`,
        ],
      };
  }
}

export function accessErrorMessage(error: unknown): string {
  if (isServiceUnavailable(error)) {
    return 'Could not check your access. The service is temporarily unavailable. Try again soon.';
  }
  const code = isApiError(error) ? error.code : undefined;
  if (code === 'github_forbidden') {
    return 'GitHub denied access to check organization administration permissions.';
  }
  if (code === 'github_unavailable' || code === 'github_rate_limited') {
    return "Could not check your access. GitHub didn't answer. Try again soon.";
  }
  return 'Could not check your access. Try again.';
}
