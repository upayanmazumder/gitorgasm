import { Play } from 'lucide-react';

import { LinkButton } from '@/components/ui';

import { DashboardButton } from './dashboard-button';
import { FlutedGlassBackdrop } from './fluted-glass-backdrop';
import styles from './hero.module.css';

export function HomeHero() {
  return (
    <section aria-labelledby="home-heading" className={styles.hero}>
      <FlutedGlassBackdrop />

      <div className={styles.center}>
        <h1 id="home-heading" className={styles.heading}>
          Commits lie.
          <br />
          Real work doesn&apos;t.
        </h1>
        <p className={styles.lead}>
          Transparent activity scores for GitHub organizations — commits, pull requests, reviews,
          and issues weighed in the open.
        </p>
        <div className={styles.actions}>
          <DashboardButton size="lg" className={styles.primaryCta} />
          <LinkButton href="#report" variant="ghost" size="lg" className={styles.secondaryCta}>
            Score a public org
          </LinkButton>
        </div>
      </div>

      <aside aria-label="Product demo preview" className={styles.pipSlot}>
        <div className={styles.pipFrame}>
          <div aria-hidden="true" className={styles.pipChrome}>
            <span className={styles.pipDot} />
            <span className={styles.pipDot} />
            <span className={styles.pipDot} />
          </div>
          <div aria-hidden="true" className={styles.pipSkeleton}>
            <span className={styles.pipBarWide} />
            <span className={styles.pipBarMid} />
            <span className={styles.pipBarShort} />
          </div>
          <span className={styles.pipPlay}>
            <Play aria-hidden="true" className={styles.pipIcon} />
          </span>
          <span className={styles.pipDuration}>0:22</span>
        </div>
      </aside>
    </section>
  );
}
