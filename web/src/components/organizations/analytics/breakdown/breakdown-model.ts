import type { Counts } from '../data';
import { COUNT_LABELS } from '../model/count-labels';
import { eventTotal } from '../model/event-total';

export type Kind = keyof Counts;

export const NO_ACTIVITY = 'No activity in this period.';

export const BREAKDOWN_VIEWS = ['donut', 'bars', 'table'] as const;
export type BreakdownView = (typeof BREAKDOWN_VIEWS)[number];

// Five slices stay readable; the table keeps all nine kinds.
const GROUPS = [
  { id: 'commits', label: 'Commits', kinds: ['commit'], color: 'var(--chart-1)' },
  {
    id: 'pulls',
    label: 'Pull requests',
    kinds: ['pr_open', 'pr_merge', 'pr_close_no_merge'],
    color: 'var(--chart-2)',
  },
  { id: 'reviews', label: 'Reviews', kinds: ['review', 'review_comment'], color: 'var(--chart-3)' },
  { id: 'comments', label: 'Comments', kinds: ['comment'], color: 'var(--chart-4)' },
  { id: 'issues', label: 'Issues', kinds: ['issue_open', 'issue_close'], color: 'var(--chart-5)' },
] as const satisfies readonly { id: string; label: string; kinds: Kind[]; color: string }[];

export interface Slice {
  id: string;
  label: string;
  count: number;
  color: string;
}

export function share(count: number, total: number): string {
  return total === 0 ? '—' : `${((count / total) * 100).toFixed(1)}%`;
}

// Groups with no activity are left out, so the chart only shows what happened.
export function slices(counts: Counts): Slice[] {
  return GROUPS.map(({ id, label, kinds, color }) => ({
    id,
    label,
    color,
    count: kinds.reduce((sum, kind) => sum + counts[kind], 0),
  })).filter(slice => slice.count > 0);
}

export interface KindRow {
  kind: Kind;
  label: string;
  count: number;
  share: string;
}

// Every kind in the usual order, with the ones that never happened moved to the end.
export function kindRows(counts: Counts): KindRow[] {
  const total = eventTotal(counts);
  const rows = (Object.keys(COUNT_LABELS) as Kind[]).map(kind => ({
    kind,
    label: COUNT_LABELS[kind],
    count: counts[kind],
    share: share(counts[kind], total),
  }));
  return [...rows.filter(row => row.count > 0), ...rows.filter(row => row.count === 0)];
}
