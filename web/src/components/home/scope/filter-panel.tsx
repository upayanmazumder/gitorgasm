import { Badge, Switch, ToggleGroup, ToggleGroupItem } from '@/components/ui';

import styles from './scope.module.css';

const segments = ['All', 'Code', 'Reviews', 'Issues'];

// A picture of the real filters: built from the same primitives, but inert and hidden from AT.
export function FilterPanel() {
  return (
    <figure className={styles.figure}>
      <div aria-hidden="true" inert className={styles.panel}>
        <div className={styles.panelHeading}>
          <p className={styles.panelTitle}>Activity filters</p>
          <Badge variant="secondary" className="h-6 text-sm">
            Example
          </Badge>
        </div>
        <div className={styles.field}>
          <p className={styles.label}>Activity</p>
          <ToggleGroup variant="outline" value={['Reviews']} className="w-full">
            {segments.map(segment => (
              <ToggleGroupItem key={segment} value={segment} className="flex-1">
                {segment}
              </ToggleGroupItem>
            ))}
          </ToggleGroup>
        </div>
        <div className={styles.field}>
          <p className={styles.label}>Period</p>
          <div className={styles.select}>
            Last 30 days
            <svg viewBox="0 0 16 16" fill="none" width="16" height="16">
              <path
                d="m4 6 4 4 4-4"
                stroke="currentColor"
                strokeWidth="1.6"
                strokeLinecap="round"
                strokeLinejoin="round"
              />
            </svg>
          </div>
        </div>
        <div className={styles.option}>
          <Switch checked />
          Hide bots
        </div>
        <div className={styles.option}>
          <span className={styles.label}>Saved view</span>
          <strong>Monthly review</strong>
        </div>
      </div>
      <figcaption className={styles.caption}>Example filters, not a working form.</figcaption>
    </figure>
  );
}
