import { isApiError, isServiceUnavailable, scoreStateMessage } from '@/api';

export function errorMessage(error: unknown, fallback: string): string {
  if (!isApiError(error)) return fallback;
  const scoreMessage = scoreStateMessage(error.code);
  if (scoreMessage) return scoreMessage;
  switch (error.code) {
    case 'invalid_query':
      return 'The scoring options are not valid. Check the dates, filters, and rules.';
    case 'invalid_name':
      return 'Preset names need 1 to 80 printable characters.';
    case 'preset_limit':
      return 'This organization has the maximum number of presets. Remove one first.';
    case 'preset_active':
      return 'Activate another preset before removing the active preset.';
    case 'preset_not_found':
      return 'This preset no longer exists. Reload the saved presets.';
    case 'not_owner':
      return 'Only current organization owners can change saved presets.';
    case 'organization_not_found':
      return 'You do not have access to this organization.';
  }
  if (error.status === 401) return 'Your session ended. Sign in again.';
  if (isServiceUnavailable(error))
    return 'The service may be temporarily unavailable. Try again in a moment.';
  return fallback;
}
