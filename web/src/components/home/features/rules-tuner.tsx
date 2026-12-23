'use client';

import type { CSSProperties } from 'react';
import { useState } from 'react';

import { calculateScore, DEFAULT_WEIGHTS, MAYA_SAMPLE } from '../sample-scores';
import styles from './features.module.css';

const TICKS = [1, 2, 3, 4, 5, 6] as const;

// Genuinely interactive scoring weight tuner derived from the shared illustrative dataset and real scorer signals.
export function RulesTuner() {
  const [reviewWeight, setReviewWeight] = useState(4);
  const commitPoints = MAYA_SAMPLE.commits * DEFAULT_WEIGHTS.commit;
  const prPoints = MAYA_SAMPLE.mergedPrs * DEFAULT_WEIGHTS.mergedPr;
  const reviewPoints = MAYA_SAMPLE.reviews * reviewWeight;
  const total = calculateScore(MAYA_SAMPLE, reviewWeight);
  const delta = total - MAYA_SAMPLE.score;

  return (
    <div className={styles.tuner}>
      <div className={styles.tunerControl}>
        <label htmlFor="review-weight-slider" className={styles.tunerLabel}>
          <span>Code review weight</span>
          <span className={styles.tunerPill}>
            {reviewWeight} {reviewWeight === 1 ? 'pt' : 'pts'}
          </span>
        </label>
        <input
          id="review-weight-slider"
          type="range"
          min={1}
          max={6}
          step={1}
          value={reviewWeight}
          onChange={event => setReviewWeight(Number(event.target.value))}
          className={styles.rangeInput}
        />
        <div className={styles.rangeTicks} aria-hidden="true">
          {TICKS.map((tick, index) => (
            <span
              key={tick}
              className={styles.rangeTick}
              style={{ '--tick-pct': index / (TICKS.length - 1) } as CSSProperties}
              data-default={tick === DEFAULT_WEIGHTS.review || undefined}
            >
              {tick === DEFAULT_WEIGHTS.review ? '3 (default)' : tick}
            </span>
          ))}
        </div>
      </div>

      <dl className={styles.equationList}>
        <div className={styles.eqRow}>
          <dt>
            {MAYA_SAMPLE.commits} commits × {DEFAULT_WEIGHTS.commit} pt
          </dt>
          <dd>{commitPoints}</dd>
        </div>
        <div className={styles.eqRow}>
          <dt>
            {MAYA_SAMPLE.mergedPrs} pull requests merged × {DEFAULT_WEIGHTS.mergedPr} pts
          </dt>
          <dd>{prPoints}</dd>
        </div>
        <div className={styles.eqRow} data-highlight="true">
          <dt>
            {MAYA_SAMPLE.reviews} code reviews × {reviewWeight} {reviewWeight === 1 ? 'pt' : 'pts'}
          </dt>
          <dd>{reviewPoints}</dd>
        </div>
        <div className={styles.eqRow}>
          <dt>Issues closed (optional weight)</dt>
          <dd>0</dd>
        </div>
      </dl>

      <div className={styles.eqTotal} aria-live="polite">
        <span className={styles.eqTotalLabel}>Maya&apos;s updated score</span>
        <div className={styles.eqTotalValues}>
          <span className={styles.eqBefore}>{MAYA_SAMPLE.score}</span>
          <span aria-hidden="true" className={styles.eqArrow}>
            →
          </span>
          <span className={styles.eqAfter}>{total}</span>
          {delta !== 0 && <span className={styles.eqDelta}>{delta > 0 ? `+${delta}` : delta}</span>}
        </div>
      </div>
    </div>
  );
}
