import type { Rejection } from './classify-enqueue-error';

export function rejectionMessage(rejection: Rejection, org: string): string {
  switch (rejection) {
    case 'invalid':
      return 'Gitorgasm did not accept this request. Check the targets and the action, then review again.';
    case 'conflict':
      return 'This request does not match its first attempt. Gitorgasm did not send it. Confirm again to send it as a new request.';
    case 'too_many':
      return 'Too many requests. Gitorgasm did not send this request. Wait a minute, then confirm again.';
    case 'origin':
      return 'Gitorgasm did not send this request. Reload the page, then try again.';
    case 'access_changed':
      return `Gitorgasm did not send this request. Your access to ${org} changed.`;
    case 'signed_out':
      return 'Your session ended. Gitorgasm did not send this request. Sign in again, then create the request again.';
    case 'reauthenticate':
      return 'Your GitHub authorization expired. Gitorgasm did not send this request. Sign in with GitHub again, then create the request again.';
  }
}
