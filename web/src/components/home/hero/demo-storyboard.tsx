'use client';

import { useEffect, useState } from 'react';
import { motion } from 'motion/react';

import styles from './demo.module.css';

interface Props {
  playing: boolean;
  expanded: boolean;
}

const SCENES = [
  {
    id: 'breakdown',
    title: 'See beyond commit counts.',
    cursor: { x: 420, y: 120 },
    tab: 'Contributors',
    rows: [
      { label: 'maya-chen', detail: '18 commits · 6 PRs · 12 reviews', score: '84', active: true },
      { label: 'dev-kapoor', detail: '24 commits · 4 PRs · 5 reviews', score: '61', active: false },
      { label: 'liam-ng', detail: '11 commits · 5 PRs · 9 reviews', score: '58', active: false },
    ],
  },
  {
    id: 'repos',
    title: 'Spot where work actually lands.',
    cursor: { x: 240, y: 80 },
    tab: 'Repositories',
    rows: [
      { label: 'core-api', detail: '42 merged PRs · 19 reviewers', score: '312', active: true },
      { label: 'web-app', detail: '31 merged PRs · 14 reviewers', score: '248', active: false },
      {
        label: 'scoring-engine',
        detail: '16 merged PRs · 8 reviewers',
        score: '144',
        active: false,
      },
    ],
  },
  {
    id: 'rules',
    title: 'Weight what your team values.',
    cursor: { x: 520, y: 210 },
    tab: 'Scoring rules',
    rows: [
      {
        label: 'Code review approved',
        detail: 'Multiplier boosted for unblocking',
        score: '+4 pts',
        active: true,
      },
      {
        label: 'Pull request merged',
        detail: 'Shipped work with review trail',
        score: '+5 pts',
        active: false,
      },
      { label: 'Commit pushed', detail: 'Baseline activity signal', score: '+1 pt', active: false },
    ],
  },
] as const;

const EASE_OUT = [0.23, 1, 0.32, 1] as const;

// Low-fidelity stylized product storyboard with an oversized pointer cursor; zero video bandwidth and swappable for MP4 later.
export function DemoStoryboard({ playing, expanded }: Props) {
  const [sceneIndex, setSceneIndex] = useState(0);

  useEffect(() => {
    if (!playing) return;
    const id = window.setInterval(() => setSceneIndex(prev => (prev + 1) % SCENES.length), 3200);
    return () => window.clearInterval(id);
  }, [playing]);

  const scene = SCENES[sceneIndex];

  return (
    <div className={styles.board}>
      <div className={styles.topBar}>
        <div className={styles.dots} aria-hidden="true">
          <span />
          <span />
          <span />
        </div>
        <div className={styles.tabs}>
          {SCENES.map((item, idx) => (
            <span
              key={item.id}
              data-active={idx === sceneIndex || undefined}
              className={styles.tab}
            >
              {item.tab}
            </span>
          ))}
        </div>
        <span className={styles.liveTag}>{playing ? 'Playing demo' : '0:22 demo'}</span>
      </div>

      <div className={styles.stageBody}>
        <div className={styles.sceneHeader}>
          <p className={styles.sceneTitle}>{scene.title}</p>
        </div>

        <div className={styles.rows}>
          {scene.rows.map(row => (
            <div key={row.label} data-active={row.active || undefined} className={styles.row}>
              <div className={styles.rowText}>
                <span className={styles.rowLabel}>{row.label}</span>
                <span className={styles.rowDetail}>{row.detail}</span>
              </div>
              <span className={styles.rowScore}>{row.score}</span>
            </div>
          ))}
        </div>

        {expanded && (
          <motion.svg
            aria-hidden="true"
            viewBox="0 0 28 28"
            className={styles.bigCursor}
            initial={false}
            animate={{ x: scene.cursor.x, y: scene.cursor.y }}
            transition={{ duration: 0.65, ease: EASE_OUT }}
          >
            <path
              d="M4 3 L23 13 L14.5 15.5 L11.5 24 Z"
              fill="var(--primary)"
              stroke="#090909"
              strokeWidth="2"
              strokeLinejoin="round"
            />
          </motion.svg>
        )}
      </div>
    </div>
  );
}
