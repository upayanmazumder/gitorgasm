import { isApiError, isServiceUnavailable, scoreStateMessage } from '@/api';

export function errorMessage(error: unknown, fallback: string): string {
  if (!isApiError(error)) return fallback;
  const scoreMessage = scoreStateMessage(error.code);
  if (scoreMessage) return scoreMessage;
  switch (error.code) {
    case 'invalid_query':
      return "The filters aren't valid. Check the dates, filters, and scoring rules.";
    case 'invalid_name':
      return 'View names need 1 to 80 printable characters.';
    case 'preset_limit':
      return 'This organization has the most saved views allowed. Delete one first.';
    case 'preset_active':
      return 'Make another view active before deleting this one.';
    case 'preset_not_found':
      return 'This view no longer exists. Reload the saved views.';
    case 'not_owner':
      return 'Only organization owners can change saved views.';
    case 'organization_not_found':
      return "You don't have access to this organization.";
  }
  if (error.status === 401) return 'Your session ended. Sign in again.';
  if (isServiceUnavailable(error))
    return 'The service may be temporarily unavailable. Try again in a moment.';
  return fallback;
}
