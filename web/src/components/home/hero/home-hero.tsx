import { LinkButton } from '@/components/ui';

import { DashboardButton } from './dashboard-button';
import { FlutedGlassBackdrop } from './fluted-glass-backdrop';
import styles from './hero.module.css';

// Normal-scrolling always-dark hero: never freezes on scroll, letting the user scroll naturally into the demo stage below.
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
    </section>
  );
}
