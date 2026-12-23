import { DEFAULT_WEIGHTS, MAYA_SAMPLE } from '../sample-scores';
import styles from './score-transition.module.css';

const ROWS = [
  {
    activity: 'Commits',
    count: MAYA_SAMPLE.commits,
    rule: `${DEFAULT_WEIGHTS.commit} pt each`,
    points: MAYA_SAMPLE.commits * DEFAULT_WEIGHTS.commit,
    highlight: false,
  },
  {
    activity: 'Pull requests merged',
    count: MAYA_SAMPLE.mergedPrs,
    rule: `${DEFAULT_WEIGHTS.mergedPr} pts each`,
    points: MAYA_SAMPLE.mergedPrs * DEFAULT_WEIGHTS.mergedPr,
    highlight: false,
  },
  {
    activity: 'Code reviews',
    count: MAYA_SAMPLE.reviews,
    rule: `${DEFAULT_WEIGHTS.review} pts each`,
    points: MAYA_SAMPLE.reviews * DEFAULT_WEIGHTS.review,
    highlight: true,
  },
] as const;

// Server Component: renders an accessible semantic table and oversized worked arithmetic with zero client hydration cost.
export function ScoreTransition() {
  return (
    <section aria-labelledby="score-transition-heading" className={styles.section}>
      <div className={styles.inner}>
        <div className={styles.left}>
          <div className={styles.scoreCallout}>
            <span className={styles.scoreNumber}>{MAYA_SAMPLE.score}</span>
            <span className={styles.scoreContext}>{MAYA_SAMPLE.name} · 30 days</span>
          </div>
          <h2 id="score-transition-heading" className={styles.heading}>
            See how Maya earned {MAYA_SAMPLE.score} points.
          </h2>
          <p className={styles.lead}>
            Commits are only the starting point. Merged pull requests and reviews carry real weight
            so quiet unblocking shows up next to shipped code.
          </p>
          <p className={styles.caveat}>
            Simplified sample using Gitorgasm&apos;s balanced default weights (1 / 4 / 3). Scores
            summarize recorded GitHub activity, never personal worth.
          </p>
        </div>

        <table className={styles.table}>
          <caption className="sr-only">Illustrative GitHub activity score breakdown</caption>
          <thead>
            <tr>
              <th scope="col">Activity</th>
              <th scope="col" className={styles.numCol}>
                Count
              </th>
              <th scope="col" className={styles.numCol}>
                Points
              </th>
            </tr>
          </thead>
          <tbody>
            {ROWS.map(row => (
              <tr key={row.activity} data-highlight={row.highlight || undefined}>
                <td>
                  <span className={styles.activityName}>{row.activity}</span>
                  <span className={styles.activityRule}>{row.rule}</span>
                </td>
                <td className={styles.countCell}>{row.count}</td>
                <td className={styles.pointsCell}>{row.points}</td>
              </tr>
            ))}
          </tbody>
          <tfoot>
            <tr>
              <th scope="row" colSpan={2}>
                Total score
              </th>
              <td className={styles.totalCell}>{MAYA_SAMPLE.score}</td>
            </tr>
          </tfoot>
        </table>
      </div>
    </section>
  );
}
