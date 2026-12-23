import type { CSSProperties } from 'react';

import styles from './hero.module.css';

interface CatClearingCloud {
  x: string;
  y: string;
  radius?: string;
}

interface Props {
  // Future hook for Phase 6: passes the fluid cat's position so a soft cloud clears ripples and color around it.
  catClearing?: CatClearingCloud;
}

type ClearingStyle = CSSProperties & {
  '--cat-clear-x'?: string;
  '--cat-clear-y'?: string;
  '--cat-clear-r'?: string;
};

// Zero-filter, zero-blur 1-layer CSS rippled glass backdrop with an optional radial clearing cloud for the cat mascot.
export function FlutedGlassBackdrop({ catClearing }: Props) {
  const style: ClearingStyle | undefined = catClearing
    ? {
        '--cat-clear-x': catClearing.x,
        '--cat-clear-y': catClearing.y,
        '--cat-clear-r': catClearing.radius ?? '220px',
      }
    : undefined;

  return (
    <div
      aria-hidden="true"
      data-cat-clearing={catClearing ? 'active' : undefined}
      className={styles.rippleStage}
      style={style}
    />
  );
}
