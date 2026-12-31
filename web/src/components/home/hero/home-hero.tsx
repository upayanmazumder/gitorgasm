import { ArrowDown } from 'lucide-react';

import { LinkButton } from '@/components/ui';

import { DashboardButton } from './dashboard-button';
import { HeadlineCat } from './headline-cat';
import styles from './hero.module.css';
import { WalkingCat } from './walking-cat';

// Centered maximalist black-and-marigold hero: masked 3D display unfold, prominent CTAs, and two playful Gitorgasm cats (headline jumper + floor stroller).
export function HomeHero() {
  return (
    <section data-hero-stage="true" aria-labelledby="home-heading" className={styles.hero}>
      <div className={styles.inner}>
        <div className={styles.headlineStage}>
          <HeadlineCat />
          <h1 id="home-heading" className={styles.headline}>
            <span className={styles.lineMask}>
              <span className={`${styles.kicker} ${styles.revealLine} ${styles.revealDelay1}`}>
                Commit count lies
              </span>
            </span>{' '}
            <span className={styles.lineMask}>
              <span className={`${styles.megaLine} ${styles.revealLine} ${styles.revealDelay2}`}>
                but{' '}
                <span translate="no" className={styles.brand}>
                  Gitorgasm
                </span>
              </span>
            </span>{' '}
            <span className={styles.lineMask}>
              <span className={`${styles.megaLine} ${styles.revealLine} ${styles.revealDelay3}`}>
                doesn&rsquo;t.
              </span>
            </span>
          </h1>
        </div>

        <div className={styles.ctaZone}>
          <p className={styles.lead}>
            See who shipped code, reviewed pull requests, and moved your GitHub org forward with
            open math you can inspect.
          </p>
          <div className={styles.actions}>
            <DashboardButton size="lg" showArrow className={styles.primaryCta} />
            <LinkButton href="#report" variant="ghost" size="lg" className={styles.secondaryCta}>
              <span>Score a public org</span>
              <span aria-hidden="true" className={styles.arrowSlot}>
                <ArrowDown className={styles.arrowDownOutgoing} />
                <ArrowDown className={styles.arrowDownIncoming} />
              </span>
            </LinkButton>
          </div>
        </div>
      </div>

      <WalkingCat />
    </section>
  );
}
