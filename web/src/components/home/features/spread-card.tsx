'use client';

import type { ReactNode } from 'react';
import { useRef } from 'react';
import type { MotionValue } from 'motion/react';
import { motion, useInView, useTransform } from 'motion/react';

import { useReducedMotion } from '@/hooks';

import styles from './features.module.css';

interface Props {
  index: number;
  title: string;
  summary: string;
  points: readonly string[];
  caveat?: string;
  surface: 'paper' | 'obsidian' | 'marigold' | 'charcoal';
  visual: ReactNode;
  scrollProgress?: MotionValue<number>;
  deckActive?: boolean;
  cardHeight?: number;
  stripHeight?: number;
}

const QUART_OUT: [number, number, number, number] = [0.25, 1, 0.5, 1];
const CIRC_OUT: [number, number, number, number] = [0.16, 1, 0.3, 1];

// Computes exact synchronized card Y transforms inside the single sticky deck so cards enter compactly and exit locked together.
function useCardY(
  index: number,
  progress: MotionValue<number>,
  cardH: number,
  strip: number
): MotionValue<number> {
  const step = cardH - strip;
  const input = [0, 1 / 3, 2 / 3, 1];
  const outputs: Record<number, number[]> = {
    0: [0, 0, 0, 0],
    1: [cardH, strip, strip, strip],
    2: [cardH * 2, cardH * 2 - step, strip * 2, strip * 2],
    3: [cardH * 3, cardH * 3 - step, cardH * 3 - step * 2, strip * 3],
  };
  return useTransform(progress, input, outputs[index] ?? [0, 0, 0, 0]);
}

function DeckCardMotion({
  index,
  scrollProgress,
  cardHeight,
  stripHeight,
  surface,
  children,
}: {
  index: number;
  scrollProgress: MotionValue<number>;
  cardHeight: number;
  stripHeight: number;
  surface: Props['surface'];
  children: ReactNode;
}) {
  const y = useCardY(index, scrollProgress, cardHeight, stripHeight);
  return (
    <motion.li
      data-surface-tone={surface}
      data-deck-card="true"
      data-last-card={index === 3 || undefined}
      style={{ y, zIndex: index + 1 }}
      className={styles.card}
    >
      {children}
    </motion.li>
  );
}

// Fades out cards 0-2's right-hand visual right as the next card collapses over them so collapsed header strips stay spotless.
function CollapsingVisual({
  index,
  scrollProgress,
  children,
}: {
  index: number;
  scrollProgress?: MotionValue<number>;
  children: ReactNode;
}) {
  const fallback = useTransform(() => 1);
  const start = index / 3 + 0.14;
  const end = (index + 1) / 3;
  const opacity = useTransform(scrollProgress ?? fallback, [0, start, end, 1], [1, 1, 0, 0]);
  if (!scrollProgress || index === 3) return <>{children}</>;
  return <motion.div style={{ opacity }}>{children}</motion.div>;
}

// Stationary card observer drives all masked descendants so overflow-hidden clips never prevent IntersectionObserver from firing.
export function SpreadCard({
  index,
  title,
  summary,
  points,
  caveat,
  surface,
  visual,
  scrollProgress,
  deckActive = false,
  cardHeight = 450,
  stripHeight = 96,
}: Props) {
  const reduced = useReducedMotion();
  const innerRef = useRef<HTMLDivElement>(null);
  const inView = useInView(innerRef, { once: true, amount: 0.12 });
  const revealed = reduced || (scrollProgress ? deckActive : inView);

  const content = (
    <div ref={innerRef} className={styles.cardInner}>
      <div className={styles.cardHeader}>
        <span className={styles.titleMask}>
          <motion.h2
            className={styles.cardTitle}
            initial={reduced ? false : { y: '104%', rotateX: -14 }}
            animate={revealed ? { y: '0%', rotateX: 0 } : { y: '104%', rotateX: -14 }}
            transition={{ duration: 0.65, ease: QUART_OUT }}
          >
            {title}
          </motion.h2>
        </span>
      </div>

      <div className={styles.cardCopy}>
        <span className={styles.copyMask}>
          <motion.p
            className={styles.cardSummary}
            initial={reduced ? false : { y: '104%', opacity: 0 }}
            animate={revealed ? { y: '0%', opacity: 1 } : { y: '104%', opacity: 0 }}
            transition={{ duration: 0.62, delay: 0.26, ease: QUART_OUT }}
          >
            {summary}
          </motion.p>
        </span>
        {caveat && (
          <motion.p
            className={styles.cardCaveat}
            initial={reduced ? false : { opacity: 0 }}
            animate={revealed ? { opacity: 1 } : { opacity: 0 }}
            transition={{ duration: 0.45, delay: 0.34, ease: QUART_OUT }}
          >
            {caveat}
          </motion.p>
        )}
      </div>

      <ul className={styles.cardPoints}>
        {points.map((point, pointIdx) => (
          <li key={point} className={styles.pointMask}>
            <motion.span
              className={styles.pointText}
              initial={reduced ? false : { y: '106%' }}
              animate={revealed ? { y: '0%' } : { y: '106%' }}
              transition={{ duration: 0.58, delay: 0.06 + pointIdx * 0.06, ease: QUART_OUT }}
            >
              {point}
            </motion.span>
          </li>
        ))}
      </ul>

      <div className={styles.cardVisual}>
        <CollapsingVisual index={index} scrollProgress={scrollProgress}>
          <motion.div
            className={styles.visualSlide}
            initial={reduced ? false : { x: '36%', opacity: 0 }}
            animate={revealed ? { x: '0%', opacity: 1 } : { x: '36%', opacity: 0 }}
            transition={{ duration: 0.7, delay: 0.08, ease: CIRC_OUT }}
          >
            {visual}
          </motion.div>
        </CollapsingVisual>
      </div>
    </div>
  );

  if (scrollProgress) {
    return (
      <DeckCardMotion
        index={index}
        scrollProgress={scrollProgress}
        cardHeight={cardHeight}
        stripHeight={stripHeight}
        surface={surface}
      >
        {content}
      </DeckCardMotion>
    );
  }

  return (
    <li data-surface-tone={surface} className={styles.card}>
      {content}
    </li>
  );
}
