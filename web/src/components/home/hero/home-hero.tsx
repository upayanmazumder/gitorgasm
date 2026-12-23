import { LinkButton } from '@/components/ui';

import { DashboardButton } from './dashboard-button';
import { FlutedGlassBackdrop } from './fluted-glass-backdrop';
import styles from './hero.module.css';

// Always-dark normal-scrolling hero: bold Bricolage type over vibrant marigold glass ripples while the walking cat carries its own clearing cloud.
export function HomeHero() {
  return (
    <section data-hero-stage="true" aria-labelledby="home-heading" className={styles.hero}>
      <FlutedGlassBackdrop />

      <div className={styles.center}>
        <h1 id="home-heading" className={styles.heading}>
          Commits lie.
          <br />
          Real work doesn&apos;t.
        </h1>
        <p className={styles.lead}>
          See how commits, pull requests, and code reviews add up across your GitHub organization.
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
