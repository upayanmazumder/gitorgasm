'use client';

import { useEffect } from 'react';

import { smallestPeriodContaining, usePeriod } from '@/components/common';

import type { Overview } from './data';
import { eventTotal } from './model/event-total';

// The default period can be empty for an organization that was quiet lately. Widen it once to the
// smallest period that holds the last activity. A period someone picked is left alone.
export function usePeriodFallback(overview: Overview | undefined) {
  const [, setPeriod, chosen] = usePeriod();
  const target =
    overview && !chosen && overview.last_activity_at && eventTotal(overview.counts) === 0
      ? smallestPeriodContaining(overview.last_activity_at, overview.state.data_as_of)
      : null;
  useEffect(() => {
    if (target) void setPeriod(target);
    // setPeriod changes identity on every render; target alone decides.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [target]);
}
