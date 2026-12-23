'use client';

import { useEffect, useRef, useState } from 'react';

import { useReducedMotion } from '@/hooks';

import styles from './walking-cat.module.css';

interface CatMotionState {
  x: number;
  targetX: number;
  facing: 1 | -1;
  mode: 'walk' | 'idle';
  modeUntil: number;
  phase: number;
  hopVel: number;
  hopY: number;
  nextBlink: number;
  blinkUntil: number;
}

const DESKTOP_CAT_WIDTH = 96;
const MOBILE_CAT_WIDTH = 78;
const DESKTOP_LEFT_MARGIN = 28;
const MOBILE_LEFT_MARGIN = 16;
const DESKTOP_PIP_CLEARANCE = 250;
const MOBILE_RIGHT_MARGIN = 24;

function getHorizontalBounds() {
  const vw = window.innerWidth;
  const isCompact = vw < 640;
  const hasDesktopPip = vw >= 1024;
  const catWidth = isCompact ? MOBILE_CAT_WIDTH : DESKTOP_CAT_WIDTH;
  const minX = isCompact ? MOBILE_LEFT_MARGIN : DESKTOP_LEFT_MARGIN;
  const rightClearance = hasDesktopPip ? DESKTOP_PIP_CLEARANCE : MOBILE_RIGHT_MARGIN;
  const maxX = Math.max(minX + 40, vw - catWidth - rightClearance);
  return { minX, maxX };
}

// Small cartoonish walking SVG cat that strolls smoothly along the bottom edge and carries a clearing cloud across the hero ripples.
export function WalkingCat() {
  const reduced = useReducedMotion();
  const [overHero, setOverHero] = useState(true);

  const rootRef = useRef<HTMLDivElement>(null);
  const hopRef = useRef<HTMLDivElement>(null);
  const flipRef = useRef<HTMLDivElement>(null);
  const bodyRef = useRef<SVGGElement>(null);
  const headRef = useRef<SVGGElement>(null);
  const tailRef = useRef<SVGGElement>(null);
  const legBLRef = useRef<SVGGElement>(null);
  const legBRRef = useRef<SVGGElement>(null);
  const legFLRef = useRef<SVGGElement>(null);
  const legFRRef = useRef<SVGGElement>(null);
  const eyesRef = useRef<SVGGElement>(null);
  const stateRef = useRef<CatMotionState | null>(null);

  // Fade the dark clearing cloud out once the visitor scrolls past the dark hero so white sections stay spotless.
  useEffect(() => {
    const hero = document.querySelector('[data-hero-stage="true"]');
    if (!hero) return;
    // Only keep the dark clearing cloud active while the dark hero actually occupies the bottom edge where the cat walks.
    const observer = new IntersectionObserver(
      entries => setOverHero(Boolean(entries[0]?.isIntersecting)),
      { rootMargin: '-82% 0px 0px 0px', threshold: 0 }
    );
    observer.observe(hero);
    return () => observer.disconnect();
  }, []);

  useEffect(() => {
    const root = rootRef.current;
    if (!root) return;

    if (reduced) {
      const { minX } = getHorizontalBounds();
      root.style.transform = `translate3d(${minX}px, 0px, 0px)`;
      return;
    }

    const pickTarget = (currentX: number) => {
      const { minX, maxX } = getHorizontalBounds();
      const span = Math.max(40, maxX - minX);
      const minStep = Math.min(120, span * 0.42);
      let next = minX + Math.random() * span;
      if (Math.abs(next - currentX) < minStep) {
        const edgeInset = Math.min(32, span * 0.14);
        next = currentX > minX + span / 2 ? minX + edgeInset : maxX - edgeInset;
      }
      return Math.min(maxX, Math.max(minX, next));
    };

    const now = performance.now();
    const initialBounds = getHorizontalBounds();
    const startX = Math.min(
      initialBounds.maxX,
      Math.max(initialBounds.minX, Math.round(window.innerWidth * 0.16))
    );
    const state: CatMotionState = {
      x: startX,
      targetX: pickTarget(startX),
      facing: 1,
      mode: 'walk',
      modeUntil: now + 4000,
      phase: 0,
      hopVel: 0,
      hopY: 0,
      nextBlink: now + 2200,
      blinkUntil: 0,
    };
    stateRef.current = state;

    let rafId = 0;
    let lastTime = now;

    const tick = (t: number) => {
      const dt = Math.min(0.05, (t - lastTime) / 1000);
      lastTime = t;

      const { minX, maxX } = getHorizontalBounds();
      if (state.x < minX) state.x = minX;
      if (state.x > maxX) state.x = maxX;
      if (state.targetX < minX) state.targetX = minX;
      if (state.targetX > maxX) state.targetX = maxX;

      let speedRatio = 0;

      if (state.mode === 'walk') {
        const diff = state.targetX - state.x;
        const dist = Math.abs(diff);
        if (dist < 4) {
          state.mode = 'idle';
          state.modeUntil = t + 2200 + Math.random() * 2600;
        } else {
          state.facing = diff >= 0 ? 1 : -1;
          const speed = Math.min(82, 42 + dist * 0.22);
          state.x += Math.sign(diff) * Math.min(dist, speed * dt);
          state.phase += dt * 8.5;
          speedRatio = 1;
        }
      } else if (t >= state.modeUntil) {
        state.targetX = pickTarget(state.x);
        state.mode = 'walk';
      }

      // Gentle spring hop physics when clicked
      if (state.hopY < 0 || state.hopVel !== 0) {
        state.hopY += state.hopVel * dt;
        state.hopVel += 640 * dt;
        if (state.hopY >= 0) {
          state.hopY = 0;
          state.hopVel = 0;
        }
      }

      // Natural blinking cadence
      if (t >= state.nextBlink) {
        state.blinkUntil = t + 130;
        state.nextBlink = t + 2800 + Math.random() * 3400;
      }
      const blinking = t < state.blinkUntil;

      // Apply pure GPU transforms directly without touching React state
      root.style.transform = `translate3d(${state.x.toFixed(2)}px, 0px, 0px)`;
      if (hopRef.current) {
        hopRef.current.style.transform = `translate3d(0px, ${state.hopY.toFixed(2)}px, 0px)`;
      }
      if (flipRef.current) {
        flipRef.current.style.transform = `scaleX(${state.facing})`;
      }

      const stride = Math.sin(state.phase) * speedRatio;
      const counterStride = Math.sin(state.phase + Math.PI) * speedRatio;
      const bob = Math.abs(Math.sin(state.phase)) * -2.2 * speedRatio;
      const idleBreath = Math.sin(t * 0.0026) * 0.9 * (1 - speedRatio);
      const tailWave = Math.sin(t * 0.0042 + state.phase * 0.35) * (speedRatio ? 14 : 9);
      const headNod = Math.sin(state.phase * 0.5) * 3 * speedRatio + Math.sin(t * 0.0018) * 2;

      if (bodyRef.current) {
        bodyRef.current.style.transform = `translate3d(0px, ${(bob + idleBreath).toFixed(2)}px, 0px)`;
      }
      if (headRef.current) {
        headRef.current.style.transform = `rotate(${headNod.toFixed(2)}deg)`;
      }
      if (tailRef.current) {
        tailRef.current.style.transform = `rotate(${tailWave.toFixed(2)}deg)`;
      }
      if (legFLRef.current) {
        legFLRef.current.style.transform = `rotate(${(stride * 22).toFixed(2)}deg)`;
      }
      if (legBRRef.current) {
        legBRRef.current.style.transform = `rotate(${(stride * 18).toFixed(2)}deg)`;
      }
      if (legFRRef.current) {
        legFRRef.current.style.transform = `rotate(${(counterStride * 22).toFixed(2)}deg)`;
      }
      if (legBLRef.current) {
        legBLRef.current.style.transform = `rotate(${(counterStride * 18).toFixed(2)}deg)`;
      }
      if (eyesRef.current) {
        eyesRef.current.style.transform = blinking ? 'scaleY(0.12)' : 'scaleY(1)';
      }

      rafId = window.requestAnimationFrame(tick);
    };

    rafId = window.requestAnimationFrame(tick);
    return () => window.cancelAnimationFrame(rafId);
  }, [reduced]);

  function handlePetClick() {
    const state = stateRef.current;
    if (!state || reduced) return;
    const { minX, maxX } = getHorizontalBounds();
    if (state.hopY === 0) state.hopVel = -220;
    state.mode = 'walk';
    state.targetX = Math.max(minX, Math.min(maxX, state.x + state.facing * 140));
  }

  return (
    <div ref={rootRef} className={styles.petRoot}>
      {/* Moving GPU clearing cloud: clears yellow glass ripples right around the cat while over the dark hero */}
      <div
        aria-hidden="true"
        data-active={overHero || undefined}
        className={styles.clearingCloud}
      />
      <div ref={hopRef} className={styles.petHop}>
        <div ref={flipRef} className={styles.petFlip}>
          <button
            type="button"
            onClick={handlePetClick}
            aria-label="Playful Gitorgasm cat companion"
            className={styles.petButton}
          >
            <svg viewBox="0 0 140 86" className={styles.petSvg} aria-hidden="true">
              {/* Sweeping tapered cartoon tail */}
              <g ref={tailRef} className={styles.tailPivot}>
                <path
                  d="M34 50 C 16 48, 8 32, 13 18 C 16 11, 24 10, 26 16"
                  fill="none"
                  stroke="#090909"
                  strokeWidth="10"
                  strokeLinecap="round"
                />
                <path
                  d="M34 50 C 16 48, 8 32, 13 18 C 16 11, 24 10, 26 16"
                  fill="none"
                  stroke="var(--primary)"
                  strokeWidth="6.5"
                  strokeLinecap="round"
                />
              </g>

              {/* Back-far leg (shaded slightly deeper gold for depth) */}
              <g ref={legBLRef} className={styles.legBLPivot}>
                <path
                  d="M39 52 C 38 64, 40 72, 42 79 C 43 82, 47 82, 50 81 C 52 80, 51 77, 49 75 C 48 68, 49 60, 50 52 Z"
                  fill="#cc8e0c"
                  stroke="#090909"
                  strokeWidth="2.2"
                  strokeLinejoin="round"
                />
              </g>

              {/* Front-far leg */}
              <g ref={legFRRef} className={styles.legFRPivot}>
                <path
                  d="M78 52 C 78 64, 79 72, 80 79 C 81 82, 85 82, 88 81 C 90 80, 89 77, 87 75 C 86 68, 86 60, 87 52 Z"
                  fill="#cc8e0c"
                  stroke="#090909"
                  strokeWidth="2.2"
                  strokeLinejoin="round"
                />
              </g>

              {/* Main bouncy cartoon body + seamless near legs + head */}
              <g ref={bodyRef} className={styles.bodyGroup}>
                {/* Back-near leg */}
                <g ref={legBRRef} className={styles.legBRPivot}>
                  <path
                    d="M44 52 C 43 64, 45 73, 47 80 C 48 83, 53 83, 56 82 C 58 81, 57 78, 55 76 C 53 69, 55 60, 56 52 Z"
                    fill="var(--primary)"
                    stroke="#090909"
                    strokeWidth="2.2"
                    strokeLinejoin="round"
                  />
                </g>

                {/* Front-near leg */}
                <g ref={legFLRef} className={styles.legFLPivot}>
                  <path
                    d="M72 52 C 72 64, 73 73, 75 80 C 76 83, 81 83, 84 82 C 86 81, 85 78, 83 76 C 81 69, 82 60, 82 52 Z"
                    fill="var(--primary)"
                    stroke="#090909"
                    strokeWidth="2.2"
                    strokeLinejoin="round"
                  />
                </g>

                {/* Smooth continuous cartoon torso masking upper leg joints */}
                <path
                  d="M32 50 C 31 35, 47 32, 68 33 C 83 34, 94 39, 95 50 C 96 59, 87 63, 73 63 L 48 63 C 37 63, 33 58, 32 50 Z"
                  fill="var(--primary)"
                  stroke="#090909"
                  strokeWidth="2.4"
                  strokeLinejoin="round"
                />
                {/* Seamless gold patch blending near legs into torso */}
                <path d="M45 55 H56 V63 H45 Z M73 55 H83 V63 H73 Z" fill="var(--primary)" />

                {/* Expressive rounded cartoon head with pointed ears, blinking eyes, and whiskers */}
                <g ref={headRef} className={styles.headPivot}>
                  <path
                    d="M84 37 L 87 15 C 87.5 11.5, 91 11.5, 95 16.5 L 102 22.5 C 106 21.5, 111 21.5, 115 23.5 L 122 15.5 C 125 11.5, 128.5 12.5, 128 16.5 L 126 35 C 129 43, 125 53, 114 55 C 101 57, 86 52, 84 42 Z"
                    fill="var(--primary)"
                    stroke="#090909"
                    strokeWidth="2.4"
                    strokeLinejoin="round"
                  />
                  <path d="M91 25 L 92 18 L 97 23 Z" fill="#090909" opacity="0.2" />
                  <path d="M117 24 L 124 18 L 123 26 Z" fill="#090909" opacity="0.2" />

                  <g ref={eyesRef} className={styles.eyesPivot}>
                    <circle cx="103" cy="37.5" r="3" fill="#090909" />
                    <circle cx="117" cy="37.5" r="3" fill="#090909" />
                    <circle cx="104" cy="36.3" r="1" fill="#ffffff" />
                    <circle cx="118" cy="36.3" r="1" fill="#ffffff" />
                  </g>

                  <path d="M109 42.5 L 112.4 42.5 L 110.7 44.5 Z" fill="#090909" />
                  <path
                    d="M107 45.8 Q 109.2 47.8 110.7 45.5 Q 112.2 47.8 114.5 45.8"
                    fill="none"
                    stroke="#090909"
                    strokeWidth="1.5"
                    strokeLinecap="round"
                  />
                  <path
                    d="M91 41 L 83 39.5 M91 44.5 L 83 45.5 M125 41 L 133 39.5 M125 44.5 L 133 45.5"
                    stroke="#090909"
                    strokeWidth="1.4"
                    strokeLinecap="round"
                    opacity="0.7"
                  />
                </g>
              </g>
            </svg>
          </button>
        </div>
      </div>
    </div>
  );
}
