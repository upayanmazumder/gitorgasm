import { isApiError } from '@/api';

// A missing report or board is an expected state, not a failure.
export function isPublicDataMissing(error: unknown): boolean {
  return isApiError(error) && error.status === 404 && error.code === 'public_data_not_found';
}

export function isScoresPending(error: unknown): boolean {
  return isApiError(error) && error.status === 503 && error.code === 'scores_pending';
}
