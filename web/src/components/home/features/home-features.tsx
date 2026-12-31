'use client';

import type { CSSProperties, ReactNode } from 'react';
import { useEffect, useRef, useState } from 'react';
import { useInView, useMotionValueEvent, useScroll } from 'motion/react';

import { useReducedMotion } from '@/hooks';

import {
  ContributorsSpread,
  RepositoriesSpread,
  RulesSpread,
  TeamsSpread,
} from './feature-visuals';
import styles from './features.module.css';
import { SpreadCard } from './spread-card';

interface SpreadItem {
  id: string;
  title: string;
  summary: string;
  points: readonly string[];
  caveat?: string;
  surface: 'paper' | 'obsidian' | 'marigold' | 'charcoal';
  render: () => ReactNode;
}

interface DeckMetrics {
  stripHeight: number;
  cardHeight: number;
  deckHeight: number;
  scrollDistance: number;
}

type DeckStyle = CSSProperties & {
  '--deck-h': string;
  '--strip-h': string;
  '--card-h': string;
  '--last-card-h': string;
  '--track-h': string;
};

const SPREADS: readonly SpreadItem[] = [
  {
    id: 'contributors',
    title: 'Contributors',
    summary: 'See who shipped code, reviewed changes, and helped others merge.',
    points: ['Commits and merged PRs', 'Code reviews given', 'Open point totals'],
    surface: 'paper',
    render: () => <ContributorsSpread />,
  },
  {
    id: 'repositories',
    title: 'Repositories',
    summary: 'See where work picked up and which repositories went quiet.',
    points: ['Daily UTC heatmaps', 'Merged PR volume', 'Custom date windows'],
    surface: 'obsidian',
    render: () => <RepositoriesSpread />,
  },
  {
    id: 'teams',
    title: 'Teams',
    summary: 'Compare teams over the same dates using the exact same scoring rules.',
    points: ['Synced GitHub teams', 'Shared date windows', 'Squad score rollups'],
    surface: 'marigold',
    render: () => <TeamsSpread />,
  },
  {
    id: 'rules',
    title: 'Scoring rules',
    summary: 'How much should a review count? Change its weight and watch the score move.',
    points: ['Custom point weights', 'Saved org presets', 'CSV and JSON exports'],
    caveat: 'Scores summarize recorded GitHub activity, never personal worth.',
    surface: 'charcoal',
    render: () => <RulesSpread />,
  },
];

const DEFAULT_METRICS: DeckMetrics = {
  stripHeight: 96,
  cardHeight: 450,
  deckHeight: 780,
  scrollDistance: 1080,
};

function computeMetrics(vw: number, vh: number): DeckMetrics {
  if (vw >= 1024) {
    if (vh >= 780) {
      return DEFAULT_METRICS;
    }
    const stripHeight = 72;
    const deckHeight = Math.max(560, Math.min(vh, 640));
    return {
      stripHeight,
      cardHeight: Math.min(410, deckHeight - stripHeight * 3),
      deckHeight,
      scrollDistance: 900,
    };
  }

  // Mobile & tablet phones: compact 60px header strips so stacked cards animate smoothly on touch scroll too.
  const stripHeight = 60;
  const deckHeight = Math.max(640, Math.min(vh, 844));
  const cardHeight = Math.min(540, Math.max(460, deckHeight - stripHeight * 3));
  return {
    stripHeight,
    cardHeight,
    deckHeight,
    scrollDistance: 960,
  };
}

// Single sticky deck driven by GPU transforms across both desktop and phone: compact cards on entry, locked strips through exit.
function InteractiveDeck({ metrics }: { metrics: DeckMetrics }) {
  const trackRef = useRef<HTMLDivElement>(null);
  const deckInView = useInView(trackRef, { once: true, amount: 0.04 });
  const [maxUnlocked, setMaxUnlocked] = useState(1);

  const { scrollYProgress } = useScroll({
    target: trackRef,
    offset: ['start start', 'end end'],
  });

  useMotionValueEvent(scrollYProgress, 'change', latest => {
    const unlocked = latest >= 0.52 ? 3 : latest >= 0.16 ? 2 : 1;
    setMaxUnlocked(prev => (unlocked > prev ? unlocked : prev));
  });

  const lastCardHeight = Math.max(metrics.cardHeight, metrics.deckHeight - metrics.stripHeight * 3);
  const deckVars: DeckStyle = {
    '--deck-h': `${metrics.deckHeight}px`,
    '--strip-h': `${metrics.stripHeight}px`,
    '--card-h': `${metrics.cardHeight}px`,
    '--last-card-h': `${lastCardHeight}px`,
    '--track-h': `${metrics.deckHeight + metrics.scrollDistance}px`,
  };

  return (
    <div ref={trackRef} className={styles.deckTrack} style={deckVars}>
      <div className={styles.stickyDeck}>
        <ol className={styles.deckList}>
          {SPREADS.map((spread, idx) => (
            <SpreadCard
              key={spread.id}
              index={idx}
              title={spread.title}
              summary={spread.summary}
              points={spread.points}
              caveat={spread.caveat}
              surface={spread.surface}
              visual={spread.render()}
              scrollProgress={scrollYProgress}
              deckActive={deckInView && idx <= maxUnlocked}
              cardHeight={metrics.cardHeight}
              stripHeight={metrics.stripHeight}
            />
          ))}
        </ol>
      </div>
    </div>
  );
}

// Runs the GPU sticky stacked card deck on both phones and desktops; falls back to static vertical reading order only under prefers-reduced-motion.
export function HomeFeatures() {
  const reduced = useReducedMotion();
  const [metrics, setMetrics] = useState<DeckMetrics | null>(null);

  useEffect(() => {
    if (reduced) return;
    const sync = () => setMetrics(computeMetrics(window.innerWidth, window.innerHeight));
    sync();
    window.addEventListener('resize', sync, { passive: true });
    return () => window.removeEventListener('resize', sync);
  }, [reduced]);

  return (
    <section
      id="how-it-works"
      data-hide-nav="true"
      aria-label="Product capabilities"
      className={styles.section}
    >
      {!reduced && metrics ? (
        <InteractiveDeck metrics={metrics} />
      ) : (
        <ol className={styles.stack}>
          {SPREADS.map((spread, idx) => (
            <SpreadCard
              key={spread.id}
              index={idx}
              title={spread.title}
              summary={spread.summary}
              points={spread.points}
              caveat={spread.caveat}
              surface={spread.surface}
              visual={spread.render()}
            />
          ))}
        </ol>
      )}
    </section>
  );
}
