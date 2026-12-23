import type { CSSProperties } from 'react';

import { FeatureVisual, type FeatureVisualData } from './feature-visual';
import styles from './features.module.css';

interface FeatureCard {
  index: string;
  title: string;
  description: string;
  bullets: readonly string[];
  tone: 'surface' | 'muted' | 'ink' | 'sun';
  visual: FeatureVisualData;
}

const CARDS: readonly FeatureCard[] = [
  {
    index: '01',
    title: "See who's shipping",
    description:
      'Every contributor score opens into the exact commits, pull requests, reviews, and issues behind it — zero black-box math.',
    bullets: [
      'Full point-by-point audit trail',
      'Stable GitHub contributor profiles',
      'CSV export straight from the server',
    ],
    tone: 'surface',
    visual: {
      kind: 'contributors',
      caption: 'Contributors · Last 30 days',
      items: [
        { label: 'maya-chen', meta: '18 commits · 6 PRs · 12 reviews', value: '84', accent: true },
        { label: 'dev-kapoor', meta: '24 commits · 4 PRs · 5 reviews', value: '61' },
        { label: 'liam-ng', meta: '11 commits · 5 PRs · 9 reviews', value: '58' },
      ],
    },
  },
  {
    index: '02',
    title: 'Find active repositories',
    description:
      'Compare repository momentum across your whole organization, filter out noise, and spot repos carrying unreviewed bottlenecks.',
    bullets: [
      'Per-repository activity totals',
      'Public & private org coverage',
      'Instant date-window slicing',
    ],
    tone: 'muted',
    visual: {
      kind: 'repositories',
      caption: 'Repositories · Merged & reviewed',
      items: [
        {
          label: 'gitorgasm/core',
          meta: '42 PRs · 19 active reviewers',
          value: '312',
          accent: true,
        },
        { label: 'gitorgasm/web', meta: '31 PRs · 14 active reviewers', value: '248' },
        { label: 'gitorgasm/scoring', meta: '16 PRs · 8 active reviewers', value: '144' },
      ],
    },
  },
  {
    index: '03',
    title: 'Compare teams cleanly',
    description:
      'Roll activity up by GitHub team on the exact same date range so platform, product, and infra squads stay legible side by side.',
    bullets: [
      'Synced directly from GitHub teams',
      'Shared UTC & local date windows',
      'Saved presets for recurring reviews',
    ],
    tone: 'ink',
    visual: {
      kind: 'teams',
      caption: 'Teams · Same 30-day window',
      items: [
        { label: 'Platform', meta: '7 contributors · 94 reviews', value: '428', accent: true },
        { label: 'Frontend', meta: '5 contributors · 63 reviews', value: '316' },
        { label: 'Data & Scoring', meta: '4 contributors · 48 reviews', value: '274' },
      ],
    },
  },
  {
    index: '04',
    title: 'Tune your own rules',
    description:
      'Every engineering culture values different work. Adjust point weights for reviews, merges, and issues, then save org-wide presets.',
    bullets: [
      'Custom weights per activity type',
      'Owner-managed global presets',
      'Shareable JSON rule configs',
    ],
    tone: 'surface',
    visual: {
      kind: 'rules',
      caption: 'Scoring rules · Active preset',
      items: [
        {
          label: 'Review approved',
          meta: 'High signal for unblocking',
          value: '+4 pts',
          accent: true,
        },
        { label: 'Pull request merged', meta: 'Completed work landed', value: '+5 pts' },
        { label: 'Commit pushed', meta: 'Baseline contribution', value: '+1 pt' },
      ],
    },
  },
];

type StackStyle = CSSProperties & { '--stack-index': number };

export function HomeFeatures() {
  return (
    <section
      id="how-it-works"
      data-hide-nav="true"
      aria-labelledby="features-heading"
      className={styles.section}
    >
      <div className={styles.intro}>
        <h2 id="features-heading" className={styles.sectionHeading}>
          Built for real engineering orgs.
        </h2>
      </div>

      <ol className={styles.stack}>
        {CARDS.map((card, idx) => (
          <li
            key={card.index}
            data-tone={card.tone}
            className={styles.card}
            style={{ '--stack-index': idx } as StackStyle}
          >
            <div className={styles.cardInner}>
              <div className={styles.cardHeader}>
                <span className={styles.cardIndex}>{card.index}</span>
                <h3 className={styles.cardTitle}>{card.title}</h3>
              </div>
              <div className={styles.cardBody}>
                <div className={styles.cardCopy}>
                  <p className={styles.cardDesc}>{card.description}</p>
                  <ul className={styles.bullets}>
                    {card.bullets.map(item => (
                      <li key={item}>{item}</li>
                    ))}
                  </ul>
                </div>
                <FeatureVisual visual={card.visual} />
              </div>
            </div>
          </li>
        ))}
      </ol>
    </section>
  );
}
