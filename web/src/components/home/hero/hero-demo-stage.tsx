'use client';

import type { ReactNode } from 'react';
import { useEffect, useRef, useState } from 'react';
import { Pause, Play } from 'lucide-react';
import { motion, useMotionValueEvent, useScroll, useTransform } from 'motion/react';

import { useReducedMotion } from '@/hooks';

import { DemoStoryboard } from './demo-storyboard';
import styles from './hero.module.css';

interface Props {
  heroCopy: ReactNode;
  backdrop: ReactNode;
}

// GPU-only scroll choreography: PiP bottom-right preview expands to near full-viewport width via transform scale/translate, then releases naturally.
export function HeroDemoStage({ heroCopy, backdrop }: Props) {
  const trackRef = useRef<HTMLElement>(null);
  const reduced = useReducedMotion();
  const [desktopMotion, setDesktopMotion] = useState(false);
  const [settled, setSettled] = useState(false);
  const [manualPlay, setManualPlay] = useState<boolean | null>(null);

  useEffect(() => {
    const mq = window.matchMedia('(min-width: 1024px) and (min-height: 680px)');
    const sync = () => setDesktopMotion(!reduced && mq.matches);
    sync();
    mq.addEventListener('change', sync);
    return () => mq.removeEventListener('change', sync);
  }, [reduced]);

  const { scrollYProgress } = useScroll({
    target: trackRef,
    offset: ['start start', 'end end'],
  });

  // Hero text lifts slightly and fades as the PiP demo scales up to claim the screen
  const copyOpacity = useTransform(scrollYProgress, [0, 0.34], [1, 0]);
  const copyY = useTransform(scrollYProgress, [0, 0.34], [0, -56]);

  // PiP frame rendered at full expanded size and scaled down via GPU transform (zero width/height layout thrash)
  const pipScale = useTransform(scrollYProgress, [0, 0.7], [0.24, 1]);
  const pipX = useTransform(scrollYProgress, [0, 0.7], ['35%', '0%']);
  const pipY = useTransform(scrollYProgress, [0, 0.7], ['34%', '0%']);

  useMotionValueEvent(scrollYProgress, 'change', latest => {
    if (!desktopMotion) return;
    const isExpanded = latest >= 0.62 && latest <= 0.99;
    setSettled(prev => (prev === isExpanded ? prev : isExpanded));
  });

  const isPlaying = manualPlay ?? (desktopMotion ? settled : false);

  function handlePipAction() {
    if (desktopMotion && !settled && trackRef.current) {
      const targetY = trackRef.current.offsetTop + trackRef.current.offsetHeight * 0.42;
      window.scrollTo({ top: targetY, behavior: 'smooth' });
      setManualPlay(true);
      return;
    }
    setManualPlay(prev => !(prev ?? isPlaying));
  }

  if (!desktopMotion) {
    return (
      <section ref={trackRef} aria-labelledby="home-heading" className={styles.heroStatic}>
        {backdrop}
        <div className={styles.center}>{heroCopy}</div>
        <div className={styles.inlineDemo}>
          <div className={styles.demoCardStatic}>
            <DemoStoryboard playing={isPlaying} expanded />
            <button
              type="button"
              onClick={handlePipAction}
              aria-label={isPlaying ? 'Pause product demo' : 'Play product demo'}
              className={styles.playToggle}
            >
              {isPlaying ? <Pause aria-hidden="true" /> : <Play aria-hidden="true" />}
              <span>{isPlaying ? 'Pause' : 'Play demo'}</span>
            </button>
          </div>
        </div>
      </section>
    );
  }

  return (
    <section ref={trackRef} aria-labelledby="home-heading" className={styles.heroTrack}>
      <div className={styles.heroSticky}>
        {backdrop}
        <motion.div style={{ opacity: copyOpacity, y: copyY }} className={styles.centerLayer}>
          <div className={styles.center}>{heroCopy}</div>
        </motion.div>

        <div className={styles.demoViewport}>
          <motion.div style={{ scale: pipScale, x: pipX, y: pipY }} className={styles.demoFrame}>
            <DemoStoryboard playing={isPlaying} expanded={settled} />
            <button
              type="button"
              onClick={handlePipAction}
              aria-label={
                settled
                  ? isPlaying
                    ? 'Pause product demo'
                    : 'Play product demo'
                  : 'Expand and play product demo'
              }
              className={settled ? styles.playToggle : styles.pipOverlayBtn}
            >
              {isPlaying ? (
                <Pause aria-hidden="true" />
              ) : (
                <Play aria-hidden="true" className={styles.playIconShift} />
              )}
              {settled && <span>{isPlaying ? 'Pause' : 'Play'}</span>}
            </button>
          </motion.div>
        </div>
      </div>
    </section>
  );
}
