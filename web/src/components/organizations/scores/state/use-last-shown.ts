import { useState } from 'react';
import type { UseQueryResult } from '@tanstack/react-query';

import { isApiError } from '@/api';

import type { ScoreResult } from '../data';

/**
 * Keeps the last board on screen when new filters can't be scored until a sync finishes.
 * waiting is true while those filters wait; a publication refetch then loads them.
 */
export function useLastShown(board: UseQueryResult<ScoreResult>) {
  const [last, setLast] = useState<ScoreResult | undefined>(board.data);
  // Adjusts state during render; the condition is false after the update, so it never repeats.
  if (board.data && board.data !== last) setLast(board.data);
  const waiting = isApiError(board.error) && board.error.code === 'scores_pending';
  return { shown: board.data ?? (waiting ? last : undefined), waiting };
}
