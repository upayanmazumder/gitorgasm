import { LinkButton } from '@/components/ui';
import { routes } from '@/lib/routes';

import { FilterPanel } from './filter-panel';
import styles from './scope.module.css';

export function HomeScope() {
  return (
    <section id="scope" aria-labelledby="scope-heading" className={styles.section}>
      <div className={styles.copy}>
        <h2 id="scope-heading">Decide what each score includes.</h2>
        <p>
          Filter by code, reviews, or issues. Pick an exact date range, or use the last 7 or 30
          days.
        </p>
        <p className={styles.boundary}>
          Scores count recorded GitHub activity. They do not measure anyone’s worth or effort.
        </p>
        <LinkButton href={routes.organizations} size="lg">
          Open dashboard
        </LinkButton>
      </div>
      <FilterPanel />
    </section>
  );
}
