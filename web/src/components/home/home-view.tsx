import { HomeFeatures } from './features';
import { HomeFooter } from './footer';
import { HomeHero } from './hero';
import { HomeNavigation } from './home-navigation';
import styles from './home.module.css';
import { LandingScroll } from './motion';
import { HomeReport } from './report';

// Focused editorial landing flow: maximalist hero -> synchronized stacked capability deck -> public org report -> footer.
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
          <HomeFeatures />
          <HomeReport />
        </main>
        <HomeFooter />
      </div>
    </LandingScroll>
  );
}
