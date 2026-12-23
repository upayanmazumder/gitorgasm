import { DEFAULT_WEIGHTS, MAYA_SAMPLE, SAMPLE_CONTRIBUTORS } from '../sample-scores';
import styles from './demo-stage.module.css';

interface Props {
  compact: boolean;
}

// Authentic product poster using the shared illustrative dataset until a recorded MP4/WebM walkthrough is supplied.
export function DemoPoster({ compact }: Props) {
  return (
    <div className={styles.poster}>
      <div className={styles.posterTop} aria-hidden="true">
        <span className={styles.posterBrand}>gitorgasm / acme-corp</span>
        <span className={styles.posterPeriod}>Last 30 days · Balanced (1 / 4 / 3)</span>
      </div>

      {!compact && (
        <div className={styles.posterGrid}>
          <div className={styles.posterLead}>
            <span className={styles.posterKicker}>Top contributor</span>
            <div className={styles.posterHeroScore}>
              <span className={styles.posterNum}>{MAYA_SAMPLE.score}</span>
              <div>
                <p className={styles.posterName}>{MAYA_SAMPLE.name}</p>
                <p className={styles.posterMeta}>
                  {MAYA_SAMPLE.commits} commits · {MAYA_SAMPLE.mergedPrs} PRs ·{' '}
                  {MAYA_SAMPLE.reviews} reviews
                </p>
              </div>
            </div>
            <div className={styles.posterWeights}>
              <span>Commit {DEFAULT_WEIGHTS.commit}pt</span>
              <span>Merge {DEFAULT_WEIGHTS.mergedPr}pts</span>
              <span className={styles.posterWeightGold}>Review {DEFAULT_WEIGHTS.review}pts</span>
            </div>
          </div>

          <div className={styles.posterBoard} aria-hidden="true">
            {SAMPLE_CONTRIBUTORS.map(row => (
              <div key={row.handle} className={styles.posterRow}>
                <span className={styles.posterHandle}>{row.handle}</span>
                <div className={styles.posterTrack}>
                  <span
                    data-lead={row.lead || undefined}
                    className={styles.posterBar}
                    style={{ width: `${row.pct}%` }}
                  />
                </div>
                <span className={styles.posterRowScore}>{row.score}</span>
              </div>
            ))}
          </div>
        </div>
      )}

      {!compact && (
        <div className={styles.posterFooter}>
          <span className={styles.posterCaption}>
            Sample 30-day workspace snapshot · Balanced defaults (1 commit / 4 merged PR / 3 review)
          </span>
        </div>
      )}
    </div>
  );
}
