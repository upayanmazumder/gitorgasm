'use client';

import { motion } from 'motion/react';

import { useReducedMotion } from '@/hooks';

import styles from './score-transition.module.css';

const ROWS = [
  { label: 'Commits', count: '18', detail: '1 pt each', points: '18', highlight: false },
  { label: 'Pull requests', count: '6', detail: '5 pts each', points: '30', highlight: false },
  { label: 'Code reviews', count: '12', detail: '3 pts each', points: '36', highlight: true },
] as const;

const EASE_OUT = [0.23, 1, 0.32, 1] as const;

export function ScoreTransition() {
  const reduced = useReducedMotion();

  return (
    <section aria-labelledby="score-transition-heading" className={styles.section}>
      <div className={styles.inner}>
        <div className={styles.copy}>
          <h2 id="score-transition-heading" className={styles.heading}>
            There&apos;s more to shipping than commits.
          </h2>
          <p className={styles.lead}>
            Pull requests, code reviews, issues, and discussions all carry real weight. Inspect
            every point behind a score instead of guessing from green squares.
          </p>
          <p className={styles.caveat}>
            Illustrative breakdown. Scores summarize recorded GitHub activity — never personal
            worth.
          </p>
        </div>

        <div className={styles.ledger} aria-label="Illustrative score breakdown">
          <div className={styles.ledgerHead}>
            <span>Activity</span>
            <span>Count</span>
            <span>Points</span>
          </div>
          {ROWS.map((row, idx) => (
            <motion.div
              key={row.label}
              data-highlight={row.highlight || undefined}
              className={styles.ledgerRow}
              initial={reduced ? false : { opacity: 0, y: 18 }}
              whileInView={{ opacity: 1, y: 0 }}
              viewport={{ once: true, amount: 0.4 }}
              transition={{ duration: 0.45, delay: reduced ? 0 : idx * 0.07, ease: EASE_OUT }}
            >
              <div className={styles.activityCell}>
                <span className={styles.activityName}>{row.label}</span>
                <span className={styles.activityDetail}>{row.detail}</span>
              </div>
              <span className={styles.tabular}>{row.count}</span>
              <span className={styles.points}>{row.points}</span>
            </motion.div>
          ))}
          <motion.div
            className={styles.totalRow}
            initial={reduced ? false : { opacity: 0, y: 20 }}
            whileInView={{ opacity: 1, y: 0 }}
            viewport={{ once: true, amount: 0.4 }}
            transition={{ duration: 0.5, delay: reduced ? 0 : 0.24, ease: EASE_OUT }}
          >
            <span className={styles.totalLabel}>Total score</span>
            <span className={styles.totalScore}>84</span>
          </motion.div>
        </div>
      </div>
    </section>
  );
}
