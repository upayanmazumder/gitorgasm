'use client';

import { motion } from 'motion/react';

import { useReducedMotion } from '@/hooks';

import {
  ContributorsVisual,
  RepositoriesVisual,
  RulesVisual,
  TeamsVisual,
} from './feature-visuals';
import styles from './features.module.css';

export type FeatureVisualKind = 'contributors' | 'repositories' | 'teams' | 'rules';

interface Props {
  kind: FeatureVisualKind;
  caption: string;
}

const EASE_OUT = [0.23, 1, 0.32, 1] as const;

const RENDERERS = {
  contributors: ContributorsVisual,
  repositories: RepositoriesVisual,
  teams: TeamsVisual,
  rules: RulesVisual,
} as const;

// One-time subtle 3D perspective settle on each bespoke feature visual (decoupled from the sticky card container).
export function FeatureVisual({ kind, caption }: Props) {
  const reduced = useReducedMotion();
  const Visual = RENDERERS[kind];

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
          <span className={styles.visualCaption}>{caption}</span>
          <span aria-hidden="true" className={styles.visualDot} />
        </div>
        <Visual />
      </motion.div>
    </div>
  );
}
