import styles from './hero.module.css';

// Zero-filter, zero-blur 1-layer CSS rippled glass backdrop; the WalkingCat carries its own moving clearing cloud on top.
export function FlutedGlassBackdrop() {
  return <div aria-hidden="true" className={styles.rippleStage} />;
}
