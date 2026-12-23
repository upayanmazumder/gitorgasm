import type { CSSProperties, ReactNode } from 'react';

import {
  ContributorsSpread,
  RepositoriesSpread,
  RulesSpread,
  TeamsSpread,
} from './feature-visuals';
import styles from './features.module.css';

interface SpreadItem {
  index: string;
  title: string;
  summary: string;
  surface: 'paper' | 'obsidian';
  layout: 'split' | 'wide' | 'reverse';
  render: () => ReactNode;
}

const SPREADS: readonly SpreadItem[] = [
  {
    index: '01',
    title: 'Who contributed what?',
    summary:
      'Every contributor row expands into category totals — commits, merged pull requests, reviews, and issues — with zero black-box math.',
    surface: 'paper',
    layout: 'split',
    render: () => <ContributorsSpread />,
  },
  {
    index: '02',
    title: 'Where is activity picking up?',
    summary:
      'Compare daily UTC activity across synced repositories over any date window so active services stand out at a glance.',
    surface: 'obsidian',
    layout: 'reverse',
    render: () => <RepositoriesSpread />,
  },
  {
    index: '03',
    title: 'How do teams compare?',
    summary:
      'Roll scores up by GitHub team over the exact same date window so platform, frontend, and data squads stay directly comparable.',
    surface: 'paper',
    layout: 'wide',
    render: () => <TeamsSpread />,
  },
  {
    index: '04',
    title: 'What should a review count for?',
    summary: 'Change the points per review and watch Maya’s score update.',
    surface: 'obsidian',
    layout: 'split',
    render: () => <RulesSpread />,
  },
];

type StackStyle = CSSProperties & { '--stack-index': number };

// Pure CSS sticky editorial spreads: four distinct layouts with crisp surface alternation and zero decorative JS reveal bloat.
export function HomeFeatures() {
  return (
    <section
      id="how-it-works"
      data-hide-nav="true"
      aria-label="Product capabilities"
      className={styles.section}
    >
      <ol className={styles.stack}>
        {SPREADS.map((spread, idx) => (
          <li
            key={spread.index}
            data-surface-tone={spread.surface}
            data-layout={spread.layout}
            className={styles.card}
            style={{ '--stack-index': idx } as StackStyle}
          >
            <div className={styles.cardInner}>
              <div className={styles.cardHeader}>
                <span className={styles.cardIndex}>{spread.index}</span>
                <h2 className={styles.cardTitle}>{spread.title}</h2>
              </div>
              <div className={styles.cardBody}>
                <p className={styles.cardSummary}>{spread.summary}</p>
                <div className={styles.cardVisual}>{spread.render()}</div>
              </div>
            </div>
          </li>
        ))}
      </ol>
    </section>
  );
}
