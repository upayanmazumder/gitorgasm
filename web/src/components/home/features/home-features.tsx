import type { CSSProperties } from 'react';

import { FeatureVisual, type FeatureVisualKind } from './feature-visual';
import styles from './features.module.css';

interface FeatureCard {
  index: string;
  title: string;
  description: string;
  bullets: readonly string[];
  tone: 'surface' | 'muted' | 'ink';
  visualKind: FeatureVisualKind;
  visualCaption: string;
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
    visualKind: 'contributors',
    visualCaption: 'Contributors · Ranked score breakdown',
  },
  {
    index: '02',
    title: 'Find active repositories',
    description:
      'Compare repository momentum across your whole organization, filter out noise, and spot repos carrying unreviewed bottlenecks.',
    bullets: [
      'Daily UTC activity heatmaps',
      'Public & private org coverage',
      'Instant date-window slicing',
    ],
    tone: 'muted',
    visualKind: 'repositories',
    visualCaption: 'gitorgasm/core · 70-day UTC heatmap',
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
    visualKind: 'teams',
    visualCaption: 'Squad comparison · Weekly velocity',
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
    visualKind: 'rules',
    visualCaption: 'Scoring weights · Active org preset',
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
                <FeatureVisual kind={card.visualKind} caption={card.visualCaption} />
              </div>
            </div>
          </li>
        ))}
      </ol>
    </section>
  );
}
