import { MascotFigure, type MascotPose } from '@/components/mascot';

import styles from './cats.module.css';

const CATS: { pose: MascotPose; caption: string }[] = [
  { pose: 'sleep', caption: 'Waiting for data' },
  { pose: 'search', caption: 'Searching' },
  { pose: 'play', caption: 'Syncing' },
  { pose: 'celebrate', caption: 'Done!' },
];

export function HomeCats() {
  return (
    <section aria-labelledby="cats-heading" className={styles.section}>
      <h2 id="cats-heading">Meet the cat</h2>
      <p className={styles.intro}>It keeps you company while your data moves.</p>
      <ul className={styles.list} role="list">
        {CATS.map(({ pose, caption }) => (
          <li key={pose} className={styles.item}>
            <MascotFigure pose={pose} size={96} />
            <span>{caption}</span>
          </li>
        ))}
      </ul>
    </section>
  );
}
