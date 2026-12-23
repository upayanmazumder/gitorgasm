'use client';

import { useEffect, useRef, useState } from 'react';
import { Pause, Play } from 'lucide-react';
import { motion, useMotionValueEvent, useScroll, useTransform } from 'motion/react';

import { useReducedMotion } from '@/hooks';

import styles from './demo-stage.module.css';

interface Props {
  // Drop in a real MP4/WebM path (e.g. "/demo.mp4") once the final product film is exported.
  videoSrc?: string;
}

interface StageGeometry {
  centerX: number;
  centerY: number;
  pipScale: number;
}

const EDGE_INSET = 20;
const PIP_WIDTH = 228;

// Dedicated empty scroll stage below the hero: the PiP video starts tucked tightly in the bottom-right corner, expands into this stage on scroll, and tucks right back into the bottom-right corner as you continue scrolling past.
export function DemoStage({ videoSrc }: Props) {
  const stageRef = useRef<HTMLElement>(null);
  const videoRef = useRef<HTMLVideoElement>(null);
  const reduced = useReducedMotion();
  const [desktopMotion, setDesktopMotion] = useState(false);
  const [geo, setGeo] = useState<StageGeometry>({ centerX: -140, centerY: -80, pipScale: 0.22 });
  const [inStage, setInStage] = useState(false);
  const [manualPlay, setManualPlay] = useState<boolean | null>(null);

  useEffect(() => {
    const mq = window.matchMedia('(min-width: 1024px) and (min-height: 680px)');
    const compute = () => {
      const enabled = !reduced && mq.matches;
      setDesktopMotion(enabled);
      if (!enabled) return;
      const vw = window.innerWidth;
      const vh = window.innerHeight;
      const expandedW = Math.min(vw * 0.86, 1140, (vh * 0.76 * 16) / 9);
      const expandedH = (expandedW * 9) / 16;
      setGeo({
        centerX: -Math.max(0, (vw - expandedW) / 2 - EDGE_INSET),
        centerY: -Math.max(0, (vh - expandedH) / 2 - EDGE_INSET),
        pipScale: Math.min(0.28, Math.max(0.18, PIP_WIDTH / expandedW)),
      });
    };
    compute();
    window.addEventListener('resize', compute, { passive: true });
    mq.addEventListener('change', compute);
    return () => {
      window.removeEventListener('resize', compute);
      mq.removeEventListener('change', compute);
    };
  }, [reduced]);

  const { scrollYProgress } = useScroll({
    target: stageRef,
    offset: ['start end', 'end start'],
  });

  // 0.00 -> 0.34: expand from bottom-right PiP into the empty stage; 0.34 -> 0.66: hold centered; 0.66 -> 0.96: shrink & tuck back to bottom-right
  const scale = useTransform(
    scrollYProgress,
    [0.05, 0.34, 0.66, 0.95],
    [geo.pipScale, 1, 1, geo.pipScale]
  );
  const x = useTransform(
    scrollYProgress,
    [0.05, 0.34, 0.66, 0.95],
    [0, geo.centerX, geo.centerX, 0]
  );
  const y = useTransform(
    scrollYProgress,
    [0.05, 0.34, 0.66, 0.95],
    [0, geo.centerY, geo.centerY, 0]
  );

  useMotionValueEvent(scrollYProgress, 'change', latest => {
    if (!desktopMotion) return;
    const expanded = latest >= 0.3 && latest <= 0.7;
    setInStage(prev => (prev === expanded ? prev : expanded));
  });

  const isPlaying = manualPlay ?? (desktopMotion ? inStage : false);

  useEffect(() => {
    const el = videoRef.current;
    if (!el || !videoSrc) return;
    if (isPlaying) {
      el.play().catch(() => setManualPlay(false));
    } else {
      el.pause();
    }
  }, [isPlaying, videoSrc]);

  function handleAction() {
    if (desktopMotion && !inStage && stageRef.current) {
      stageRef.current.scrollIntoView({ behavior: 'smooth', block: 'center' });
      setManualPlay(true);
      return;
    }
    setManualPlay(prev => !(prev ?? isPlaying));
  }

  const videoBody = (
    <div className={styles.playerInner}>
      {videoSrc ? (
        <video
          ref={videoRef}
          src={videoSrc}
          muted
          loop
          playsInline
          preload="metadata"
          className={styles.videoEl}
        />
      ) : (
        (inStage || !desktopMotion) && (
          <div className={styles.placeholder}>
            <span className={styles.placeholderLabel}>Product demo</span>
            <span className={styles.placeholderSub}>
              {isPlaying ? 'Playing preview' : 'Video slot ready — drop in MP4 / WebM'}
            </span>
          </div>
        )
      )}

      <button
        type="button"
        onClick={handleAction}
        aria-label={
          inStage || !desktopMotion
            ? isPlaying
              ? 'Pause product demo'
              : 'Play product demo'
            : 'Expand product demo'
        }
        className={inStage || !desktopMotion ? styles.controlBtn : styles.pipCoverBtn}
      >
        {isPlaying ? (
          <Pause aria-hidden="true" />
        ) : (
          <Play aria-hidden="true" className={styles.playNudge} />
        )}
        {(inStage || !desktopMotion) && <span>{isPlaying ? 'Pause' : 'Play'}</span>}
      </button>

      <div aria-hidden="true" className={styles.scrubber}>
        <span data-playing={isPlaying || undefined} className={styles.scrubberFill} />
      </div>
    </div>
  );

  if (!desktopMotion) {
    return (
      <section
        id="demo-stage"
        ref={stageRef}
        aria-label="Product demonstration"
        className={styles.stageStatic}
      >
        <div className={styles.inlineFrame}>{videoBody}</div>
      </section>
    );
  }

  return (
    <>
      <section
        id="demo-stage"
        ref={stageRef}
        aria-label="Product demonstration"
        className={styles.stageTrack}
      />
      <motion.aside
        aria-label="Product demo video"
        style={{ scale, x, y }}
        className={styles.floatingPip}
      >
        {videoBody}
      </motion.aside>
    </>
  );
}
