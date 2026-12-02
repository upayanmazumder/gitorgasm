import type { Counts } from '../data';

const labels: Record<keyof Counts, string> = {
  commit: 'Commits',
  pr_open: 'Pull requests opened',
  pr_merge: 'Pull requests merged',
  pr_close_no_merge: 'Pull requests closed without merge',
  review: 'Reviews',
  review_comment: 'Review comments',
  comment: 'Comments',
  issue_open: 'Issues opened',
  issue_close: 'Issues closed',
};

interface Props {
  counts: Counts;
}

export function ActivityCounts({ counts }: Props) {
  return (
    <dl className="grid min-w-0 gap-4 md:grid-cols-3">
      {(Object.keys(labels) as (keyof Counts)[]).map(kind => (
        <div key={kind} className="min-w-0 space-y-1">
          <dt className="text-sm text-muted-foreground">{labels[kind]}</dt>
          <dd className="font-semibold tabular-nums">{counts[kind]}</dd>
        </div>
      ))}
    </dl>
  );
}

export function eventTotal(counts: Counts): number {
  return Object.values(counts).reduce((total, count) => total + count, 0);
}
