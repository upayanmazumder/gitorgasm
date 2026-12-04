import { KeyValueList } from '@/components/common';
import { formatCount } from '@/utils/number';

import type { ScoreTotals } from '../data';

const categories = [
  ['commits', 'Commits'],
  ['pullRequests', 'Pull requests'],
  ['reviews', 'Reviews'],
  ['reviewComments', 'Review comments'],
  ['issues', 'Issues'],
  ['comments', 'Comments'],
] as const;

const points = (value: number) => `${Number(value.toFixed(2))} points`;

export function ScoreDetails({ row }: { row: ScoreTotals }) {
  return (
    <KeyValueList
      columns={3}
      items={[
        ...categories.map(([key, label]) => ({
          label,
          value: (
            <span className="tabular">
              {formatCount(row.counts[key])} events, {points(row.breakdown[key])}
            </span>
          ),
        })),
        {
          label: 'Penalties',
          value: <span className="tabular">{points(row.breakdown.penalties)}</span>,
        },
      ]}
    />
  );
}
