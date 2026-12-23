import { LinkButton } from '@/components/ui';

import { DashboardButton } from './dashboard-button';
import { FlutedGlassBackdrop } from './fluted-glass-backdrop';
import { HeroDemoStage } from './hero-demo-stage';
import styles from './hero.module.css';

export function HomeHero() {
  const heroCopy = (
    <>
      <h1 id="home-heading" className={styles.heading}>
        Commits lie.
        <br />
        Real work doesn&apos;t.
      </h1>
      <p className={styles.lead}>
        Transparent activity scores for GitHub organizations — commits, pull requests, reviews, and
        issues weighed in the open.
      </p>
      <div className={styles.actions}>
        <DashboardButton size="lg" className={styles.primaryCta} />
        <LinkButton href="#report" variant="ghost" size="lg" className={styles.secondaryCta}>
          Score a public org
        </LinkButton>
      </div>
    </>
  );

  return <HeroDemoStage heroCopy={heroCopy} backdrop={<FlutedGlassBackdrop />} />;
}
