'use client';

import { useEffect, useRef } from 'react';

import { useReducedMotion } from '@/hooks';

import { CatFigure } from './cat-figure';
import styles from './walking-cat.module.css';

interface PerchState {
  perchIdx: number;
  targetIdx: number;
  x: number;
  y: number;
  fromX: number;
  fromY: number;
  toX: number;
  toY: number;
  mode: 'sit' | 'crouch' | 'leap';
  modeT: number;
  nextLeapAt: number;
  facing: 1 | -1;
  squashY: number;
  squashVel: number;
  earFlick: number;
  nextEar: number;
  nextBlink: number;
  blinkUntil: number;
}

const DESKTOP_PERCHES = [0.86, 0.56, 0.72] as const;
const MOBILE_PERCHES = [0.86, 0.64] as const;

function getPerches() {
  return window.matchMedia('(min-width: 520px)').matches ? DESKTOP_PERCHES : MOBILE_PERCHES;
}

const clamp = (v: number, lo: number, hi: number) => Math.max(lo, Math.min(hi, v));
const lerp = (a: number, b: number, k: number) => a + (b - a) * k;

// Second hero cat (warm-ivory tuxedo coat): perches directly atop the monumental headline and makes parabolic arc leaps across the letters.
export function HeadlineCat() {
  const reduced = useReducedMotion();
  const rootRef = useRef<HTMLDivElement>(null);
  const flipRef = useRef<HTMLDivElement>(null);
  const svgRef = useRef<SVGSVGElement>(null);
  const bodyRef = useRef<SVGGElement>(null);
  const headRef = useRef<SVGGElement>(null);
  const earLRef = useRef<SVGGElement>(null);
  const earRRef = useRef<SVGGElement>(null);
  const eyesRef = useRef<SVGGElement>(null);
  const pupilsRef = useRef<SVGGElement>(null);
  const tailBaseRef = useRef<SVGGElement>(null);
  const tailTipRef = useRef<SVGGElement>(null);
  const ringRef = useRef<SVGGElement>(null);
  const legNFRef = useRef<SVGGElement>(null);
  const legFFRef = useRef<SVGGElement>(null);
  const legNBRef = useRef<SVGGElement>(null);
  const legFBRef = useRef<SVGGElement>(null);
  const stateRef = useRef<PerchState | null>(null);

  useEffect(() => {
    const root = rootRef.current;
    if (!root) return;

    const getPerchX = (idx: number) => {
      const hostWidth = root.parentElement?.clientWidth ?? 640;
      const catWidth = root.offsetWidth || 92;
      const perches = getPerches();
      const frac = perches[idx % perches.length] ?? 0.86;
      return clamp(hostWidth * frac - catWidth * 0.5, 8, Math.max(12, hostWidth - catWidth - 8));
    };

    const setStaticPerch = () => {
      const px = getPerchX(0);
      root.style.transform = `translate3d(${px.toFixed(1)}px, 0px, 0px)`;
      if (flipRef.current) flipRef.current.style.transform = 'scaleX(-1)';
      if (svgRef.current) svgRef.current.style.transform = 'rotate(-14deg)';
      if (legNBRef.current) legNBRef.current.style.transform = 'scaleY(0.32)';
      if (legFBRef.current) legFBRef.current.style.transform = 'scaleY(0.32)';
    };

    if (reduced) {
      setStaticPerch();
      window.addEventListener('resize', setStaticPerch, { passive: true });
      return () => window.removeEventListener('resize', setStaticPerch);
    }

    const now = performance.now();
    const initialX = getPerchX(0);
    const state: PerchState = {
      perchIdx: 0,
      targetIdx: 0,
      x: initialX,
      y: 0,
      fromX: initialX,
      fromY: 0,
      toX: initialX,
      toY: 0,
      mode: 'sit',
      modeT: 0,
      nextLeapAt: now + 3800,
      facing: -1,
      squashY: 1,
      squashVel: 0,
      earFlick: 0,
      nextEar: now + 2000,
      nextBlink: now + 2400,
      blinkUntil: 0,
    };
    stateRef.current = state;

    const startLeap = (t: number) => {
      const perches = getPerches();
      const nextIdx = (state.perchIdx + 1) % perches.length;
      const destX = getPerchX(nextIdx);
      state.targetIdx = nextIdx;
      state.fromX = state.x;
      state.fromY = 0;
      state.toX = destX;
      state.toY = 0;
      state.facing = destX >= state.x ? 1 : -1;
      state.mode = 'crouch';
      state.modeT = 0;
      state.nextLeapAt = t + 5200 + Math.random() * 2800;
    };

    const onResize = () => {
      if (state.mode === 'sit') {
        state.x = getPerchX(state.perchIdx);
      } else {
        state.toX = getPerchX(state.targetIdx);
      }
    };
    window.addEventListener('resize', onResize, { passive: true });

    let rafId = 0;
    let visible = true;
    let lastTime = now;

    const tick = (t: number) => {
      if (!visible) {
        rafId = 0;
        return;
      }
      const dt = Math.min(0.05, (t - lastTime) / 1000);
      lastTime = t;

      let sitBlend = 1;
      let leapArcLift = 0;
      let airTilt = 0;
      let legStretch = 0;

      if (state.mode === 'sit') {
        if (t >= state.nextLeapAt) startLeap(t);
      } else if (state.mode === 'crouch') {
        state.modeT = Math.min(1, state.modeT + dt / 0.24);
        sitBlend = 1 - state.modeT;
        state.squashY = lerp(1, 0.78, state.modeT);
        if (state.modeT >= 1) {
          state.mode = 'leap';
          state.modeT = 0;
          state.squashY = 1.12;
          state.squashVel = 0;
        }
      } else {
        state.modeT = Math.min(1, state.modeT + dt / 0.72);
        sitBlend = 0;
        const p = state.modeT;
        const easedX = 0.5 - 0.5 * Math.cos(Math.PI * p);
        state.x = lerp(state.fromX, state.toX, easedX);
        const span = Math.abs(state.toX - state.fromX);
        const arcH = clamp(44 + span * 0.14, 46, 94);
        leapArcLift = -Math.sin(Math.PI * p) * arcH;
        airTilt = -Math.cos(Math.PI * p) * 20;
        legStretch = Math.sin(Math.PI * p) * 34;
        if (p >= 1) {
          state.mode = 'sit';
          state.perchIdx = state.targetIdx;
          state.x = state.toX;
          state.squashY = 0.82;
          state.squashVel = 2.8;
        }
      }

      if (state.mode !== 'crouch') {
        const force = (1 - state.squashY) * 130 - state.squashVel * 11;
        state.squashVel += force * dt;
        state.squashY += state.squashVel * dt;
      }

      if (t >= state.nextEar) {
        state.nextEar = t + 2600 + Math.random() * 3400;
        state.earFlick = -16;
      }
      state.earFlick = lerp(state.earFlick, 0, 1 - Math.exp(-14 * dt));

      if (t >= state.nextBlink) {
        state.blinkUntil = t + 120;
        state.nextBlink = t + 2800 + Math.random() * 3200;
      }
      const blinking = t < state.blinkUntil;
      const tailWave = Math.sin(t * 0.0041 + 1.2) * (state.mode === 'leap' ? 18 : 11);
      const breathe = 1 + Math.sin(t * 0.0026 + 0.8) * 0.022;
      const hindScaleY = 1 - sitBlend * 0.68;
      const svgTilt = -14 * sitBlend + airTilt;

      root.style.transform = `translate3d(${state.x.toFixed(2)}px, ${leapArcLift.toFixed(2)}px, 0px)`;
      if (flipRef.current) flipRef.current.style.transform = `scaleX(${state.facing})`;
      if (svgRef.current) {
        svgRef.current.style.transform = `rotate(${svgTilt.toFixed(2)}deg) scaleY(${state.squashY.toFixed(3)})`;
      }
      if (bodyRef.current) bodyRef.current.style.transform = `scaleY(${breathe.toFixed(4)})`;
      if (earLRef.current)
        earLRef.current.style.transform = `rotate(${state.earFlick.toFixed(2)}deg)`;
      if (tailBaseRef.current) {
        tailBaseRef.current.style.transform = `rotate(${tailWave.toFixed(2)}deg)`;
      }
      if (tailTipRef.current) {
        tailTipRef.current.style.transform = `rotate(${(tailWave * 0.75).toFixed(2)}deg)`;
      }
      if (ringRef.current) {
        ringRef.current.style.transform = `translate3d(0px, ${(Math.sin(t * 0.0055) * 2.2).toFixed(2)}px, 0px)`;
      }
      if (legNFRef.current) {
        legNFRef.current.style.transform = `rotate(${(-legStretch).toFixed(2)}deg)`;
      }
      if (legFFRef.current) {
        legFFRef.current.style.transform = `rotate(${(-legStretch * 0.85).toFixed(2)}deg)`;
      }
      if (legNBRef.current) {
        legNBRef.current.style.transform = `rotate(${legStretch.toFixed(2)}deg) scaleY(${hindScaleY.toFixed(3)})`;
      }
      if (legFBRef.current) {
        legFBRef.current.style.transform = `rotate(${(legStretch * 0.85).toFixed(2)}deg) scaleY(${hindScaleY.toFixed(3)})`;
      }
      if (eyesRef.current)
        eyesRef.current.style.transform = blinking ? 'scaleY(0.16)' : 'scaleY(1)';

      rafId = window.requestAnimationFrame(tick);
    };

    const stage = root.closest('[data-hero-stage="true"]');
    const observer =
      stage && typeof IntersectionObserver !== 'undefined'
        ? new IntersectionObserver(
            entries => {
              const inView = Boolean(entries[0]?.isIntersecting);
              if (inView === visible) return;
              visible = inView;
              if (visible && !rafId) {
                lastTime = performance.now();
                rafId = window.requestAnimationFrame(tick);
              } else if (!visible && rafId) {
                window.cancelAnimationFrame(rafId);
                rafId = 0;
              }
            },
            { threshold: 0 }
          )
        : null;
    if (stage && observer) observer.observe(stage);

    rafId = window.requestAnimationFrame(tick);
    return () => {
      observer?.disconnect();
      if (rafId) window.cancelAnimationFrame(rafId);
      window.removeEventListener('resize', onResize);
    };
  }, [reduced]);

  function handleLeapClick() {
    const state = stateRef.current;
    const root = rootRef.current;
    if (!state || !root || reduced || state.mode !== 'sit') return;
    const hostWidth = root.parentElement?.clientWidth ?? 640;
    const catWidth = root.offsetWidth || 92;
    const perches = getPerches();
    const nextIdx = (state.perchIdx + 1) % perches.length;
    const frac = perches[nextIdx] ?? 0.12;
    const destX = clamp(
      hostWidth * frac - catWidth * 0.5,
      8,
      Math.max(12, hostWidth - catWidth - 8)
    );
    state.targetIdx = nextIdx;
    state.fromX = state.x;
    state.toX = destX;
    state.facing = destX >= state.x ? 1 : -1;
    state.mode = 'crouch';
    state.modeT = 0;
    state.nextLeapAt = performance.now() + 5600;
  }

  const figure = (
    <CatFigure
      coat="ivory"
      svgRef={svgRef}
      bodyRef={bodyRef}
      headRef={headRef}
      earLRef={earLRef}
      earRRef={earRRef}
      eyesRef={eyesRef}
      pupilsRef={pupilsRef}
      tailBaseRef={tailBaseRef}
      tailTipRef={tailTipRef}
      ringRef={ringRef}
      legNFRef={legNFRef}
      legFFRef={legFFRef}
      legNBRef={legNBRef}
      legFBRef={legFBRef}
    />
  );

  if (reduced) {
    return (
      <div ref={rootRef} aria-hidden="true" className={styles.perchRoot}>
        <div ref={flipRef} className={styles.petFlip}>
          {figure}
        </div>
      </div>
    );
  }

  return (
    <div ref={rootRef} className={styles.perchRoot}>
      <button
        type="button"
        onClick={handleLeapClick}
        aria-label="Make the headline cat leap across the title"
        className={styles.petButton}
      >
        <div ref={flipRef} className={styles.petFlip}>
          {figure}
        </div>
      </button>
    </div>
  );
}
