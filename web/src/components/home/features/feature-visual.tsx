'use client';

import { motion } from 'motion/react';

import { useReducedMotion } from '@/hooks';

import styles from './features.module.css';

export interface FeatureVisualData {
  kind: 'contributors' | 'repositories' | 'teams' | 'rules';
  caption: string;
  items: readonly { label: string; meta: string; value: string; accent?: boolean }[];
}

interface Props {
  visual: FeatureVisualData;
}

const EASE_OUT = [0.23, 1, 0.32, 1] as const;

// One-time subtle 3D perspective settle on the visual panel (decoupled from the sticky card container to avoid clipping).
export function FeatureVisual({ visual }: Props) {
  const reduced = useReducedMotion();

  return (
    <div className={styles.visualPerspective}>
      <motion.div
        className={styles.visualCard}
        initial={reduced ? false : { opacity: 0, y: 24, rotateX: 9, rotateY: -5, scale: 0.96 }}
        whileInView={{ opacity: 1, y: 0, rotateX: 0, rotateY: 0, scale: 1 }}
        viewport={{ once: true, amount: 0.3 }}
        transition={{ duration: 0.7, ease: EASE_OUT }}
      >
        <div className={styles.visualHeader}>
          <span className={styles.visualCaption}>{visual.caption}</span>
          <span aria-hidden="true" className={styles.visualDot} />
        </div>
        <div className={styles.visualList}>
          {visual.items.map(item => (
            <div
              key={item.label}
              data-accent={item.accent || undefined}
              className={styles.visualRow}
            >
              <div className={styles.visualRowText}>
                <span className={styles.visualLabel}>{item.label}</span>
                <span className={styles.visualMeta}>{item.meta}</span>
              </div>
              <span className={styles.visualValue}>{item.value}</span>
            </div>
          ))}
        </div>
      </motion.div>
    </div>
  );
}
