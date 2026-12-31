import Link from 'next/link';

import { BrandLink } from '@/components/brand';
import { ExternalLink } from '@/components/common';
import { routes } from '@/lib/routes';

import { DashboardButton } from '../hero';
import styles from './footer.module.css';
import { SleepingCat } from './sleeping-cat';

// Saaspo-inspired dark maximalist wordmark footer matching the hero's obsidian-and-marigold editorial voice.
export function HomeFooter() {
  return (
    <footer className={styles.footer}>
      <div className={styles.inner}>
        <div className={styles.topGrid}>
          <div className={styles.brandCol}>
            <BrandLink size={28} />
            <p className={styles.pitch}>
              Transparent GitHub organization activity scoring across commits, pull requests, and
              code reviews.
            </p>
            <div className={styles.ctaWrap}>
              <DashboardButton size="lg" showArrow className={styles.footerCta} />
            </div>
          </div>

          <div className={styles.columns}>
            <div className={styles.linkCol}>
              <h2 className={styles.colHeading}>Product</h2>
              <ul className={styles.linkList}>
                <li>
                  <a href="#how-it-works" className={styles.navLink}>
                    How it works
                  </a>
                </li>
                <li>
                  <a href="#report" className={styles.navLink}>
                    Public org report
                  </a>
                </li>
                <li>
                  <Link href={routes.organizations} className={styles.navLink}>
                    Organizations
                  </Link>
                </li>
              </ul>
            </div>

            <div className={styles.linkCol}>
              <h2 className={styles.colHeading}>Open source</h2>
              <ul className={styles.linkList}>
                <li>
                  <ExternalLink
                    href="https://github.com/upayanmazumder/gitorgasm"
                    className={styles.navLink}
                  >
                    GitHub repository
                  </ExternalLink>
                </li>
                <li>
                  <ExternalLink
                    href="https://github.com/upayanmazumder/gitorgasm/tree/main/scoring"
                    className={styles.navLink}
                  >
                    Scoring engine
                  </ExternalLink>
                </li>
              </ul>
            </div>
          </div>
        </div>

        <div className={styles.wordmarkStage}>
          <div className={styles.wordmarkWrap}>
            <SleepingCat />
            <p translate="no" aria-hidden="true" className={styles.wordmark}>
              Gitorgasm
            </p>
          </div>
        </div>

        <div className={styles.colophon}>
          <span className={styles.note}>© 2026 Gitorgasm</span>
          <span className={styles.note}>
            Scores summarize recorded GitHub activity. Not affiliated with GitHub.
          </span>
        </div>
      </div>
    </footer>
  );
}
