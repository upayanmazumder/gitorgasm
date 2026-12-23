'use client';

import { useEffect, useState } from 'react';

import { BrandLink } from '@/components/brand';
import { ThemeToggle } from '@/components/shell';
import { LinkButton } from '@/components/ui';

import { DashboardButton } from './hero';
import styles from './home.module.css';

// Disconnected floating island navbar that cleanly retreats while the visitor scrolls through stacked feature cards.
export function HomeNavigation() {
  const [hidden, setHidden] = useState(false);

  useEffect(() => {
    const target = document.querySelector('[data-hide-nav="true"]');
    if (!target) return;

    const observer = new IntersectionObserver(
      entries => {
        const entry = entries[0];
        if (!entry) return;
        setHidden(entry.isIntersecting);
      },
      { rootMargin: '-8% 0px -72% 0px', threshold: 0 }
    );

    observer.observe(target);
    return () => observer.disconnect();
  }, []);

  return (
    <header
      data-nav="landing"
      data-hidden={hidden || undefined}
      inert={hidden || undefined}
      className={styles.header}
    >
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
