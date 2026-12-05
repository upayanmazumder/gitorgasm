import { isApiError, isServiceUnavailable, scoreStateMessage } from '@/api';
import { SERVICE_UNAVAILABLE, SESSION_ENDED } from '@/components/common/copy';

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
      return "We couldn't find this organization, or you don't have access to it.";
  }
  if (error.status === 401) return SESSION_ENDED;
  if (isServiceUnavailable(error)) return SERVICE_UNAVAILABLE;
  return fallback;
}
