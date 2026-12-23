import { BrandLink } from '@/components/brand';
import { ThemeToggle } from '@/components/shell';
import { LinkButton } from '@/components/ui';

import { DashboardButton } from './hero';
import styles from './home.module.css';

export function HomeNavigation() {
  return (
    <header data-nav="landing" className={styles.header}>
      <nav aria-label="Main navigation" className={`${styles.navOuter} ${styles.nav}`}>
        <div className={styles.island}>
          <BrandLink size={24} />
        </div>
        <div className={styles.island}>
          <LinkButton href="#report" variant="ghost" size="sm" className={styles.hideSmall}>
            Public report
          </LinkButton>
          <ThemeToggle />
          <DashboardButton size="sm" />
        </div>
      </nav>
    </header>
  );
}
