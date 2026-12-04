import type { Rejection } from './classify-enqueue-error';

export function rejectionMessage(rejection: Rejection, org: string): string {
  switch (rejection) {
    case 'invalid':
      return 'Gitorgasm did not accept this request. Check the people and the action, then review again.';
    case 'conflict':
      return "This doesn't match the first try, so Gitorgasm didn't send it. Confirm again to send it as new.";
    case 'too_many':
      return 'Too many requests, so Gitorgasm did not send this one. Wait a minute, then try again.';
    case 'origin':
      return 'Gitorgasm did not send this request. Reload the page, then try again.';
    case 'access_changed':
      return `Gitorgasm did not send this request. Your access to ${org} changed.`;
    case 'signed_out':
      return 'Your session ended, so Gitorgasm did not send this request. Sign in, then try again.';
    case 'reauthenticate':
      return 'Your GitHub authorization expired. Gitorgasm did not send this request. Sign in again, then try again.';
  }
}
