'use client';

import type { RefObject } from 'react';
import { useEffect, useRef, useState } from 'react';
import { Pause, Play } from 'lucide-react';
import { motion, useMotionValueEvent, useScroll, useTransform } from 'motion/react';

import { useReducedMotion } from '@/hooks';

import { DemoPoster } from './demo-poster';
import styles from './demo-stage.module.css';

interface Props {
  // Drop in a real MP4/WebM path (e.g. "/demo.mp4") once the final product film is exported.
  videoSrc?: string;
  captionsSrc?: string;
}

interface StageGeometry {
  centerX: number;
  centerY: number;
  pipScale: number;
}

const EDGE_INSET = 20;
const PIP_WIDTH = 176;

interface DesktopPipProps {
  stageRef: RefObject<HTMLElement | null>;
  videoSrc?: string;
  captionsSrc?: string;
}

// Mounted ONLY on eligible fine-pointer desktops so mobile and reduced-motion never attach scroll listeners.
function DesktopDemoPip({ stageRef, videoSrc, captionsSrc }: DesktopPipProps) {
  const videoRef = useRef<HTMLVideoElement>(null);
  const [geo, setGeo] = useState<StageGeometry>({ centerX: -140, centerY: -80, pipScale: 0.18 });
  const [inStage, setInStage] = useState(false);
  const [hideBelow, setHideBelow] = useState(false);
  const [manualPlay, setManualPlay] = useState<boolean | null>(null);

  useEffect(() => {
    const compute = () => {
      const vw = window.innerWidth;
      const vh = window.innerHeight;
      const expandedW = Math.min(vw * 0.84, 1120, (vh * 0.72 * 16) / 9);
      const expandedH = (expandedW * 9) / 16;
      setGeo({
        centerX: -Math.max(0, (vw - expandedW) / 2 - EDGE_INSET),
        centerY: -Math.max(0, (vh - expandedH) / 2 - EDGE_INSET),
        pipScale: Math.min(0.22, Math.max(0.15, PIP_WIDTH / expandedW)),
      });
    };
    compute();
    window.addEventListener('resize', compute, { passive: true });
    return () => window.removeEventListener('resize', compute);
  }, []);

  // Hide the corner PiP cleanly once the stacked spreads or closing form enter view so it never blocks interactive controls.
  useEffect(() => {
    const targets = Array.from(
      document.querySelectorAll('[data-hide-nav="true"], [data-hide-pip="true"]')
    );
    if (targets.length === 0) return;
    const visible = new Set<Element>();
    const observer = new IntersectionObserver(
      entries => {
        for (const entry of entries) {
          if (entry.isIntersecting) visible.add(entry.target);
          else visible.delete(entry.target);
        }
        setHideBelow(visible.size > 0);
      },
      { threshold: 0.01, rootMargin: '0px 0px 48px 0px' }
    );
    for (const el of targets) observer.observe(el);
    return () => observer.disconnect();
  }, []);

  const { scrollYProgress } = useScroll({
    target: stageRef,
    offset: ['start end', 'end start'],
  });

  const scale = useTransform(
    scrollYProgress,
    [0.06, 0.34, 0.66, 0.94],
    [geo.pipScale, 1, 1, geo.pipScale]
  );
  const x = useTransform(
    scrollYProgress,
    [0.06, 0.34, 0.66, 0.94],
    [0, geo.centerX, geo.centerX, 0]
  );
  const y = useTransform(
    scrollYProgress,
    [0.06, 0.34, 0.66, 0.94],
    [0, geo.centerY, geo.centerY, 0]
  );

  useMotionValueEvent(scrollYProgress, 'change', latest => {
    const expanded = latest >= 0.3 && latest <= 0.7;
    setInStage(prev => {
      if (prev && !expanded) setManualPlay(null);
      return prev === expanded ? prev : expanded;
    });
  });

  const isPlaying = Boolean(videoSrc) && (manualPlay ?? inStage);

  useEffect(() => {
    const el = videoRef.current;
    if (!el || !videoSrc) return;
    if (isPlaying) el.play().catch(() => setManualPlay(false));
    else el.pause();
  }, [isPlaying, videoSrc]);

  function handleExpandOrToggle() {
    if (!inStage && stageRef.current) {
      stageRef.current.scrollIntoView({ behavior: 'smooth', block: 'center' });
      if (videoSrc) setManualPlay(true);
      return;
    }
    if (videoSrc) setManualPlay(prev => !(prev ?? isPlaying));
  }

  const hidden = hideBelow && !inStage;

  return (
    <motion.aside
      aria-label="Product demo preview"
      data-hidden={hidden || undefined}
      inert={hidden || undefined}
      style={{ scale, x, y }}
      className={styles.floatingPip}
    >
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
          >
            <track kind="captions" src={captionsSrc} label="English captions" />
          </video>
        ) : (
          <DemoPoster compact={!inStage} />
        )}

        {!inStage && (
          <button
            type="button"
            onClick={handleExpandOrToggle}
            aria-label="Jump to product walkthrough"
            className={styles.pipCoverBtn}
          >
            <Play aria-hidden="true" className={styles.playNudge} />
          </button>
        )}

        {inStage && videoSrc && (
          <button
            type="button"
            onClick={handleExpandOrToggle}
            aria-label={isPlaying ? 'Pause product demo' : 'Play product demo'}
            className={styles.controlBtn}
          >
            {isPlaying ? <Pause aria-hidden="true" /> : <Play aria-hidden="true" />}
            <span>{isPlaying ? 'Pause' : 'Play'}</span>
          </button>
        )}
      </div>
    </motion.aside>
  );
}

// Dedicated demo stage below the hero: expands the corner PiP cleanly into the stage, then tucks it back to bottom-right before fading cleanly ahead of interactive cards.
export function DemoStage({ videoSrc, captionsSrc }: Props) {
  const stageRef = useRef<HTMLElement>(null);
  const reduced = useReducedMotion();
  const [desktopMotion, setDesktopMotion] = useState(false);

  useEffect(() => {
    const mq = window.matchMedia('(min-width: 1024px) and (min-height: 680px) and (pointer: fine)');
    const navConn = (navigator as Navigator & { connection?: { saveData?: boolean } }).connection;
    const sync = () => setDesktopMotion(!reduced && mq.matches && navConn?.saveData !== true);
    sync();
    mq.addEventListener('change', sync);
    return () => mq.removeEventListener('change', sync);
  }, [reduced]);

  if (!desktopMotion) {
    return (
      <section
        id="demo-stage"
        ref={stageRef}
        aria-label="Product demonstration"
        className={styles.stageStatic}
      >
        <div className={styles.inlineFrame}>
          {videoSrc ? (
            <video
              src={videoSrc}
              controls
              playsInline
              preload="metadata"
              className={styles.videoEl}
            >
              <track kind="captions" src={captionsSrc} label="English captions" />
            </video>
          ) : (
            <DemoPoster compact={false} />
          )}
        </div>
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
      >
        <div className={styles.stageHeader}>
          <span className={styles.stageTag}>Product preview</span>
          <span className={styles.stageDuration}>0:22 walkthrough</span>
        </div>
      </section>
      <DesktopDemoPip stageRef={stageRef} videoSrc={videoSrc} captionsSrc={captionsSrc} />
    </>
  );
}
