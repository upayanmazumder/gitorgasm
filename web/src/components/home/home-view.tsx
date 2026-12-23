import { DemoStage } from './demo';
import { HomeFeatures } from './features';
import { HomeFooter } from './footer';
import { HomeHero, WalkingCat } from './hero';
import { HomeNavigation } from './home-navigation';
import styles from './home.module.css';
import { LandingScroll } from './motion';
import { HomeReport } from './report';
import { ScoreTransition } from './score-transition';

export function HomeView() {
  return (
    <LandingScroll>
      <div data-surface="landing" className={styles.page}>
        <a href="#home-content" className={styles.skip}>
          Skip to content
        </a>
        <HomeNavigation />
        <main id="home-content" tabIndex={-1} className={styles.main}>
          <HomeHero />
          <DemoStage />
          <ScoreTransition />
          <HomeFeatures />
          <HomeReport />
        </main>
        <HomeFooter />
        <WalkingCat />
      </div>
    </LandingScroll>
  );
}
