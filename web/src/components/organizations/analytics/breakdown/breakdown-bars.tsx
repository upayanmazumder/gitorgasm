import { BarList } from '@/components/common';

import type { Counts } from '../data';
import { eventsLabel } from '../model';
import { kindRows, NO_ACTIVITY } from './breakdown-model';

export function BreakdownBars({ counts }: { counts: Counts }) {
  const items = kindRows(counts)
    .filter(row => row.count > 0)
    .map(row => ({ key: row.kind, label: row.label, value: row.count }));
  if (items.length === 0) {
    return <p className="text-sm text-muted-foreground">{NO_ACTIVITY}</p>;
  }
  return <BarList items={items} valueLabel={eventsLabel} />;
}
