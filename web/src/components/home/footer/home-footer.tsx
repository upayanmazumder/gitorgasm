import { BrandLink } from '@/components/brand';
import { LinkButton } from '@/components/ui';

import styles from './footer.module.css';

export function HomeFooter() {
  return (
    <footer className={styles.footer}>
      <div className={styles.inner}>
        <BrandLink size={24} />
        <div className={styles.meta}>
          <LinkButton external href="https://github.com/upayanmazumder/gitorgasm" variant="link">
            GitHub
          </LinkButton>
          <span className={styles.note}>Not affiliated with GitHub</span>
          <span className={styles.note}>© 2026 Gitorgasm</span>
        </div>
      </div>
    </footer>
  );
}
