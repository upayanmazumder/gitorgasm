import { WavingMascot } from '@/components/mascot';
import { LinkButton } from '@/components/ui';

import { ContributionScoreboard } from '../scoreboard';
import { DashboardButton } from './dashboard-button';
import styles from './hero.module.css';

export function HomeHero() {
  return (
    <section aria-labelledby="home-heading" className={styles.hero}>
      <div className={styles.copy}>
        <h1 id="home-heading">See who moves your GitHub organization forward.</h1>
        <p className={styles.lead}>
          Gitorgasm scores contributors, repositories, and teams from real GitHub activity.
        </p>
        <div className={styles.actions}>
          <DashboardButton size="lg" />
          <LinkButton href="#how-it-works" variant="outline" size="lg">
            How it works
          </LinkButton>
        </div>
        <p className={styles.note}>Sign in with GitHub to start.</p>
      </div>
      <div className={styles.product}>
        <div className={styles.mascot}>
          <WavingMascot />
        </div>
        <ContributionScoreboard />
      </div>
    </section>
  );
}
