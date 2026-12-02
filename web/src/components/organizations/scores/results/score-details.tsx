import type { ScoreTotals } from '../data';

const categories = [
  ['commits', 'Commits'],
  ['pullRequests', 'Pull requests'],
  ['reviews', 'Reviews'],
  ['reviewComments', 'Review comments'],
  ['issues', 'Issues'],
  ['comments', 'Comments'],
] as const;

export function ScoreDetails({ row }: { row: ScoreTotals }) {
  return (
    <details>
      <summary className="cursor-pointer">Counts and points</summary>
      <dl className="mt-3 space-y-2 text-sm">
        {categories.map(([key, label]) => (
          <div key={key}>
            <dt>{label}</dt>
            <dd className="tabular-nums">
              {row.counts[key]} activities, {Number(row.breakdown[key].toFixed(2))} points
            </dd>
          </div>
        ))}
        <div>
          <dt>Penalties</dt>
          <dd className="tabular-nums">{Number(row.breakdown.penalties.toFixed(2))} points</dd>
        </div>
      </dl>
    </details>
  );
}
