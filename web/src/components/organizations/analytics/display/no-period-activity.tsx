'use client';

import {
  periodOption,
  smallestPeriodContaining,
  usePeriod,
  type Period,
} from '@/components/common';
import { Button } from '@/components/ui';
import { NO_ACTIVITY_IN_PERIOD } from '@/lib/copy';
import { formatUtcDay } from '@/utils/time';

interface Props {
  period: Period;
  lastActivityAt: string;
  dataAsOf: string | null;
}

export function NoPeriodActivity({ period, lastActivityAt, dataAsOf }: Props) {
  const [, setPeriod] = usePeriod();
  const target = smallestPeriodContaining(lastActivityAt, dataAsOf);
  const days = periodOption(period).days ?? 0;

  return (
    <div className="flex flex-col items-start gap-3">
      <p className="text-muted-foreground">
        {NO_ACTIVITY_IN_PERIOD(days, formatUtcDay(lastActivityAt.slice(0, 10)))}
      </p>
      <Button variant="outline" size="sm" onClick={() => void setPeriod(target)}>
        Show {periodOption(target).label}
      </Button>
    </div>
  );
}
