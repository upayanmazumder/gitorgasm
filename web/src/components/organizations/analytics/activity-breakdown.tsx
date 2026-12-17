'use client';

import { parseAsStringLiteral, useQueryState } from 'nuqs';

import { SectionCard } from '@/components/common';

import {
  BREAKDOWN_VIEWS,
  BreakdownBars,
  BreakdownDonut,
  BreakdownSwitch,
  BreakdownTable,
} from './breakdown';
import type { Counts } from './data';

const viewParser = parseAsStringLiteral(BREAKDOWN_VIEWS).withDefault('donut');

// The chosen view lives in the URL so a shared link opens the same view.
export function ActivityBreakdown({ counts }: { counts: Counts }) {
  const [view, setView] = useQueryState(
    'breakdown',
    viewParser.withOptions({ history: 'replace' })
  );
  return (
    <SectionCard
      title="Breakdown"
      description="Every recorded activity type in this period."
      actions={<BreakdownSwitch value={view} onChange={next => void setView(next)} />}
    >
      {view === 'donut' && <BreakdownDonut counts={counts} />}
      {view === 'bars' && <BreakdownBars counts={counts} />}
      {view === 'table' && <BreakdownTable counts={counts} />}
    </SectionCard>
  );
}
